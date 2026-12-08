package cleaner

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/wkqco33/pc_cleaner/internal/scanner"
)

func TestValidateTargetFor_RemoteHomeAndRoot(t *testing.T) {
	cases := []struct {
		name    string
		item    scanner.CacheItem
		homeDir string
		goos    string
		wantErr bool
	}{
		{
			name:    "원격 루트 거부",
			item:    scanner.CacheItem{Type: scanner.TypeDir, Path: "/"},
			homeDir: "/home/alice",
			goos:    "linux",
			wantErr: true,
		},
		{
			name:    "원격 홈 디렉토리 전체 거부",
			item:    scanner.CacheItem{Type: scanner.TypeDir, Path: "/home/alice/"},
			homeDir: "/home/alice",
			goos:    "linux",
			wantErr: true,
		},
		{
			name:    "원격 홈 하위 캐시 허용",
			item:    scanner.CacheItem{Type: scanner.TypeDir, Path: "/home/alice/.cache/pip"},
			homeDir: "/home/alice",
			goos:    "linux",
			wantErr: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTargetFor(tc.item, tc.homeDir, tc.goos)
			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateTargetFor() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateCommand_Whitelist(t *testing.T) {
	if err := ValidateCommand([]string{"docker", "system", "prune", "-f"}); err != nil {
		t.Errorf("허용된 docker 명령 거부됨: %v", err)
	}
	if err := ValidateCommand([]string{"journalctl", "--vacuum-size=100M"}); err != nil {
		t.Errorf("허용된 journalctl 명령 거부됨: %v", err)
	}
	if err := ValidateCommand([]string{"rm", "-rf", "/"}); err == nil {
		t.Error("허용되지 않은 명령이 통과되었습니다")
	}
}

func TestLocalBackend_CleanTo(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "cache.bin")
	if err := os.WriteFile(f, []byte("12345"), 0644); err != nil {
		t.Fatal(err)
	}

	var b Backend = NewLocalBackend()
	var buf bytes.Buffer
	res := b.CleanTo(&buf, []scanner.ScanResult{
		{
			Item:   scanner.CacheItem{Name: "테스트 캐시", Path: dir, Type: scanner.TypeDir},
			Exists: true,
			Size:   5,
		},
	}, false)

	if len(res) != 1 || !res[0].Success || res[0].Freed != 5 {
		t.Fatalf("LocalBackend.CleanTo 결과 불일치: %+v", res)
	}
}
