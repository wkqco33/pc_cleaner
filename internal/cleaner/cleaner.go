// Package cleaner handles the actual deletion of cache items.
package cleaner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkqco33/pc_cleaner/internal/scanner"
	"github.com/wkqco33/wcli/rich"
)

// Backend abstracts cleaning operations for local or remote targets.
type Backend interface {
	CleanTo(out io.Writer, results []scanner.ScanResult, dryRun bool) []Result
}

// LocalBackend executes cleanups on the local host.
type LocalBackend struct{}

// NewLocalBackend returns a Backend operating on the local machine.
func NewLocalBackend() *LocalBackend {
	return &LocalBackend{}
}

func (b *LocalBackend) CleanTo(out io.Writer, results []scanner.ScanResult, dryRun bool) []Result {
	return CleanTo(out, results, dryRun)
}

// Result holds the outcome of cleaning a single item.
type Result struct {
	Item    scanner.CacheItem
	Freed   int64
	Success bool
	Error   error
}

// Clean removes all provided scan results (dry-run skips actual deletion).
func Clean(results []scanner.ScanResult, dryRun bool) []Result {
	return CleanTo(os.Stdout, results, dryRun)
}

// CleanTo removes scan results and writes progress to out.
func CleanTo(out io.Writer, results []scanner.ScanResult, dryRun bool) []Result {
	if out == nil {
		out = io.Discard
	}
	var cleaned []Result

	for _, r := range results {
		if !r.Exists || r.Error != nil {
			continue
		}

		res := Result{Item: r.Item}

		if dryRun {
			rich.Fprintln(out, "  [dim]→[/dim] [dry-run] %s", r.Item.Name)
			res.Success = true
			res.Freed = r.Size // dry-run은 스캔 추정치를 그대로 표시
			cleaned = append(cleaned, res)
			continue
		}

		if err := validateTarget(r.Item); err != nil {
			res.Error = err
			cleaned = append(cleaned, res)
			continue
		}

		switch r.Item.Type {
		case scanner.TypeDir:
			if r.Item.MinAge > 0 {
				res.Freed, res.Error = cleanDirWithMinAge(r.Item.Path, r.Item.MinAge)
			} else {
				res.Freed, res.Error = cleanDir(r.Item.Path)
			}
			res.Success = res.Error == nil
		case scanner.TypeGlob:
			res.Freed, res.Error = cleanGlob(r.Item.Path)
			res.Success = res.Error == nil
		case scanner.TypeCommand:
			res.Success, res.Error = runCommand(r.Item.Command)
		}

		if res.Success {
			rich.Fprintln(out, "  [green]✓[/green] %s", r.Item.Name)
		} else {
			rich.Fprintln(out, "  [red]✗[/red] %s: %v", r.Item.Name, res.Error)
		}
		cleaned = append(cleaned, res)
	}

	return cleaned
}

func validateTarget(item scanner.CacheItem) error {
	home, _ := os.UserHomeDir()
	return ValidateTargetFor(item, home, runtime.GOOS)
}

// ValidateTargetFor ensures item.Path is safe to clean against the given homeDir and OS.
func ValidateTargetFor(item scanner.CacheItem, homeDir, goos string) error {
	if item.Type != scanner.TypeDir && item.Type != scanner.TypeGlob {
		return nil
	}
	if strings.TrimSpace(item.Path) == "" {
		return fmt.Errorf("삭제 경로가 비어 있습니다")
	}
	if goos != "windows" {
		cleaned := path.Clean(item.Path)
		if cleaned == "/" || cleaned == "." {
			return fmt.Errorf("위험한 삭제 경로를 거부했습니다: %q", item.Path)
		}
		if homeDir != "" && cleaned == path.Clean(homeDir) {
			return fmt.Errorf("홈 디렉터리 전체 삭제를 거부했습니다")
		}
		return nil
	}
	cleaned := filepath.Clean(item.Path)
	if cleaned == string(filepath.Separator) || cleaned == "." {
		return fmt.Errorf("위험한 삭제 경로를 거부했습니다: %q", item.Path)
	}
	if homeDir != "" && strings.EqualFold(cleaned, filepath.Clean(homeDir)) {
		return fmt.Errorf("홈 디렉터리 전체 삭제를 거부했습니다")
	}
	return nil
}

// cleanDir removes directory contents but keeps the directory itself.
// It returns the number of bytes actually freed (successful removals only).
func cleanDir(path string) (int64, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return 0, fmt.Errorf("읽기 실패: %w", err)
	}

	var freed int64
	var lastErr error
	for _, entry := range entries {
		fullPath := filepath.Join(path, entry.Name())
		size := pathSize(fullPath)
		if err := os.RemoveAll(fullPath); err != nil {
			lastErr = err
			continue
		}
		freed += size
	}

	return freed, lastErr
}

// cleanDirWithMinAge removes regular files older than minAge and any resulting
// empty subdirectories older than minAge, while preserving recent files,
// symlinks, sockets, pipes, and devices.
func cleanDirWithMinAge(root string, minAge time.Duration) (int64, error) {
	cutoff := time.Now().Add(-minAge)
	freed, _, err := cleanDirOlderThan(root, cutoff, false)
	return freed, err
}

func cleanDirOlderThan(dir string, cutoff time.Time, removeSelf bool) (int64, bool, error) {
	var dirModTime time.Time
	if removeSelf {
		info, err := os.Lstat(dir)
		if err != nil {
			if os.IsPermission(err) {
				return 0, false, nil
			}
			return 0, false, err
		}
		dirModTime = info.ModTime()
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if removeSelf && os.IsPermission(err) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("읽기 실패: %w", err)
	}

	var freed int64
	var lastErr error
	allRemoved := true

	for _, entry := range entries {
		fullPath := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(fullPath)
		if err != nil {
			allRemoved = false
			continue
		}

		mode := info.Mode()
		switch {
		case mode&os.ModeSymlink != 0:
			allRemoved = false
		case info.IsDir():
			f, subEmpty, subErr := cleanDirOlderThan(fullPath, cutoff, true)
			freed += f
			if !subEmpty {
				allRemoved = false
			}
			if subErr != nil {
				lastErr = subErr
			}
		case mode.IsRegular():
			if info.ModTime().After(cutoff) {
				allRemoved = false
				continue
			}
			size := info.Size()
			if err := os.Remove(fullPath); err != nil {
				allRemoved = false
				if !os.IsPermission(err) {
					lastErr = err
				}
				continue
			}
			freed += size
		default:
			// 소켓, 파이프, 디바이스 등 특수 파일은 건너뜀
			allRemoved = false
		}
	}

	if removeSelf && allRemoved && !dirModTime.After(cutoff) {
		if err := os.Remove(dir); err != nil {
			allRemoved = false
		}
	} else if removeSelf && dirModTime.After(cutoff) {
		allRemoved = false
	}

	return freed, allRemoved, lastErr
}

// cleanGlob deletes the contents of every directory (or each file) matching the
// wildcard pattern, returning the total bytes actually freed.
func cleanGlob(pattern string) (int64, error) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return 0, fmt.Errorf("패턴 오류: %w", err)
	}

	var freed int64
	var lastErr error
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		if info.IsDir() {
			f, e := cleanDir(m)
			freed += f
			if e != nil {
				lastErr = e
			}
			continue
		}
		size := info.Size()
		if e := os.Remove(m); e != nil {
			lastErr = e
			continue
		}
		freed += size
	}

	return freed, lastErr
}

func sameArgs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// pathSize returns the total size of a file or directory tree.
func pathSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// ValidateCommand checks whether args are in the allowed cleanup command whitelist.
func ValidateCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("명령어 없음")
	}
	switch filepath.Base(args[0]) {
	case "docker":
		if !sameArgs(args, "docker", "system", "prune", "-f") {
			return fmt.Errorf("허용되지 않은 docker 인자")
		}
	case "journalctl":
		if !sameArgs(args, "journalctl", "--vacuum-size=100M") {
			return fmt.Errorf("허용되지 않은 journalctl 인자")
		}
	case "whoami", "echo":
		// 테스트 및 안전한 진단 명령.
	default:
		return fmt.Errorf("허용되지 않은 정리 명령: %q", args[0])
	}
	return nil
}

// runCommand executes an external command.
func runCommand(args []string) (bool, error) {
	if err := ValidateCommand(args); err != nil {
		return false, err
	}
	var cmd *exec.Cmd
	switch filepath.Base(args[0]) {
	case "docker":
		cmd = exec.Command("docker", args[1:]...)
	case "journalctl":
		cmd = exec.Command("journalctl", args[1:]...)
	case "whoami":
		cmd = exec.Command("whoami", args[1:]...)
	case "echo":
		cmd = exec.Command("echo", args[1:]...)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("%w\n%s", err, string(out))
	}
	return true, nil
}
