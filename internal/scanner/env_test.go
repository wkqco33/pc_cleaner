package scanner

import (
	"strings"
	"testing"
)

func TestGetItemsFor_LinuxRemoteFromAnyHost(t *testing.T) {
	env := TargetEnv{
		GOOS:       "linux",
		HomeDir:    "/home/remoteuser",
		TempDir:    "/tmp",
		IsElevated: false,
	}

	items := GetItemsFor(env)
	if len(items) == 0 {
		t.Fatal("linux 대상 항목이 비어 있으면 안 됩니다")
	}

	var foundPip, foundThumb bool
	for _, it := range items {
		if it.Type != TypeCommand {
			if strings.Contains(it.Path, `\`) {
				t.Errorf("linux 경로에 백슬래시가 포함되면 안 됩니다: %q (%s)", it.Path, it.Name)
			}
		}
		if it.Name == "pip 캐시" {
			foundPip = true
			if it.Path != "/home/remoteuser/.cache/pip" {
				t.Errorf("pip 캐시 경로 불일치: got %q, want %q", it.Path, "/home/remoteuser/.cache/pip")
			}
		}
		if it.Name == "Thumbnail 캐시" {
			foundThumb = true
			if it.Path != "/home/remoteuser/.cache/thumbnails" {
				t.Errorf("Thumbnail 캐시 경로 불일치: got %q, want %q", it.Path, "/home/remoteuser/.cache/thumbnails")
			}
		}
	}
	if !foundPip || !foundThumb {
		t.Errorf("기대한 항목 누락: pip=%v, thumb=%v", foundPip, foundThumb)
	}
}

func TestGetItemsFor_DarwinRemoteAndDedup(t *testing.T) {
	env := TargetEnv{
		GOOS:       "darwin",
		HomeDir:    "/Users/macuser",
		TempDir:    "/var/folders/xx/T",
		IsElevated: false,
	}

	items := GetItemsFor(env)
	var foundCaches, foundSwiftPM bool
	for _, it := range items {
		if it.Name == "시스템 사용자 캐시" {
			foundCaches = true
			if it.Path != "/Users/macuser/Library/Caches" {
				t.Errorf("darwin 캐시 경로 불일치: %q", it.Path)
			}
		}
		if it.Name == "Swift Package 캐시" {
			foundSwiftPM = true
		}
	}
	if !foundCaches {
		t.Error("시스템 사용자 캐시 항목이 있어야 합니다")
	}
	if foundSwiftPM {
		t.Error("중첩된 Swift Package 캐시는 dedupNested에 의해 제거되어야 합니다")
	}
}

func TestLocalBackend_ImplementsBackend(t *testing.T) {
	var b Backend = NewLocalBackend()
	env := b.Env()
	if env.GOOS == "" {
		t.Error("LocalBackend.Env().GOOS가 비어 있으면 안 됩니다")
	}
	res := b.Scan([]CacheItem{{Name: "없는경로", Path: "/nonexistent_pcc_test_path", Type: TypeDir, Category: "테스트"}})
	if len(res) != 1 || res[0].Exists {
		t.Errorf("존재하지 않는 경로 스캔 결과 불일치: %+v", res)
	}
}
