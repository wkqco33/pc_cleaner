// Package scanner provides cache path discovery and size calculation.
package scanner

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ItemType classifies a cache item's cleanup method.
type ItemType int

const (
	TypeDir     ItemType = iota // 디렉토리 내용물 삭제
	TypeCommand                 // 외부 명령 실행
	TypeGlob                    // 와일드카드 경로(여러 프로필 등) 일괄 처리
)

// CacheItem represents a single cleanable cache target.
type CacheItem struct {
	Name          string
	Path          string   // TypeDir/TypeGlob일 때 사용 (TypeGlob은 와일드카드 포함)
	Command       []string // TypeCommand일 때 사용
	Type          ItemType
	Category      string
	RequiresAdmin bool          // 관리자/root 권한이 있어야 삭제 가능한 경로
	MinAge        time.Duration // 0보다 크면 해당 기간 이상 수정되지 않은 일반 파일만 정리 (소켓/링크 제외)
}

// ScanResult holds scan output for a single CacheItem.
type ScanResult struct {
	Item       CacheItem
	Size       int64
	Exists     bool
	Error      error
	NeedsAdmin bool // 권한 부족으로 정리에서 제외해야 함
}

// GetItems returns all cache items applicable to the current OS.
func GetItems() []CacheItem {
	return GetItemsFor(LocalEnv())
}

// GetItemsFor returns all cache items applicable to the given TargetEnv.
func GetItemsFor(env TargetEnv) []CacheItem {
	items := commonItemsFor(env)
	switch env.GOOS {
	case "darwin":
		items = append(items, darwinItemsFor(env)...)
	case "windows":
		items = append(items, windowsItemsFor(env)...)
	case "linux":
		items = append(items, linuxItemsFor(env)...)
	}
	return dedupNestedFor(items, env.GOOS)
}

func dedupNested(items []CacheItem) []CacheItem {
	return dedupNestedFor(items, LocalEnv().GOOS)
}

// dedupNestedFor drops directory items whose path is nested under another
// listed directory item (e.g. ~/Library/Caches/org.swift.swiftpm under
// ~/Library/Caches) to avoid double-counting and double-deletion.
func dedupNestedFor(items []CacheItem, goos string) []CacheItem {
	out := make([]CacheItem, 0, len(items))
	for i, item := range items {
		if item.Type == TypeDir && item.Path != "" {
			nested := false
			for j, other := range items {
				if i == j || other.Type != TypeDir || other.Path == "" {
					continue
				}
				if isAncestorFor(goos, other.Path, item.Path) {
					nested = true
					break
				}
			}
			if nested {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func isAncestor(parent, child string) bool {
	return isAncestorFor(LocalEnv().GOOS, parent, child)
}

// isAncestorFor reports whether parent is a strict ancestor directory of child.
func isAncestorFor(goos, parent, child string) bool {
	if goos == "windows" {
		p := cleanTargetPath("windows", parent)
		c := cleanTargetPath("windows", child)
		if strings.EqualFold(p, c) {
			return false
		}
		return strings.HasPrefix(strings.ToLower(c), strings.ToLower(p)+`\`)
	}
	p := path.Clean(parent)
	c := path.Clean(child)
	if p == c {
		return false
	}
	return strings.HasPrefix(c, p+"/")
}

// Scan calculates sizes for all items concurrently.
func Scan(items []CacheItem) []ScanResult {
	type indexedResult struct {
		index  int
		result ScanResult
	}

	results := make([]ScanResult, len(items))
	updates := make(chan indexedResult, len(items))
	var wg sync.WaitGroup

	for i, item := range items {
		wg.Add(1)
		go func(idx int, ci CacheItem) {
			defer wg.Done()
			updates <- indexedResult{index: idx, result: scanItem(ci)}
		}(i, item)
	}

	go func() {
		wg.Wait()
		close(updates)
	}()
	for update := range updates {
		results[update.index] = update.result
	}
	return results
}

func scanItem(item CacheItem) ScanResult {
	res := ScanResult{Item: item}

	if item.RequiresAdmin && !isElevated() {
		res.NeedsAdmin = true
	}

	switch item.Type {
	case TypeCommand:
		// 명령형 항목은 실행 파일이 설치된 경우에만 정리 후보로 표시한다.
		if len(item.Command) == 0 {
			res.Error = fmt.Errorf("명령어가 비어 있습니다")
			return res
		}
		if _, err := exec.LookPath(item.Command[0]); err != nil {
			res.Error = fmt.Errorf("명령어를 찾을 수 없습니다: %s", item.Command[0])
			return res
		}
		res.Exists = true
		res.Size = -1
		return res

	case TypeGlob:
		matches, _ := filepath.Glob(item.Path)
		for _, m := range matches {
			info, err := os.Stat(m)
			if err != nil {
				continue
			}
			res.Exists = true
			if info.IsDir() {
				res.Size += dirSize(m)
			} else {
				res.Size += info.Size()
			}
		}
		return res

	default: // TypeDir
		info, err := os.Stat(item.Path)
		if err != nil {
			if os.IsNotExist(err) {
				res.Exists = false
				return res
			}
			res.Error = err
			return res
		}
		res.Exists = true
		if info.IsDir() {
			if item.MinAge > 0 {
				res.Size = dirSizeWithMinAge(item.Path, item.MinAge)
			} else {
				res.Size = dirSize(item.Path)
			}
		} else {
			res.Size = info.Size()
		}
		return res
	}
}

func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 접근 불가 항목은 skip
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// dirSizeWithMinAge sums sizes of regular files older than minAge, skipping symlinks and special files.
func dirSizeWithMinAge(path string, minAge time.Duration) int64 {
	cutoff := time.Now().Add(-minAge)
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 접근 불가 항목은 skip
		}
		mode := d.Type()
		if mode&os.ModeSymlink != 0 || d.IsDir() || !mode.IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if !info.ModTime().After(cutoff) {
			total += info.Size()
		}
		return nil
	})
	return total
}
