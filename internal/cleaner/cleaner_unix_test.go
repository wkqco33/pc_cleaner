//go:build !windows

package cleaner_test

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkqco33/pc_cleaner/internal/cleaner"
	"github.com/wkqco33/pc_cleaner/internal/scanner"
)

// TestClean_DirWithMinAge_PreservesSocket: 유닉스 소켓 및 이를 포함한 디렉토리는 삭제되지 않아야 함
func TestClean_DirWithMinAge_PreservesSocket(t *testing.T) {
	dir := t.TempDir()
	sockDir := filepath.Join(dir, "ssh-agent")
	if err := os.Mkdir(sockDir, 0755); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(sockDir, "agent.123")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(sockPath, oldTime, oldTime)
	_ = os.Chtimes(sockDir, oldTime, oldTime)

	sr := scanner.ScanResult{
		Item: scanner.CacheItem{
			Name:   "임시 파일",
			Path:   dir,
			Type:   scanner.TypeDir,
			MinAge: 24 * time.Hour,
		},
		Size:   0,
		Exists: true,
	}

	results := cleaner.Clean([]scanner.ScanResult{sr}, false)
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("정리 실패: %+v", results)
	}

	if _, err := os.Lstat(sockPath); os.IsNotExist(err) {
		t.Error("유닉스 소켓 파일은 삭제되면 안 됩니다")
	}
	if _, err := os.Stat(sockDir); os.IsNotExist(err) {
		t.Error("소켓이 들어있는 디렉토리는 삭제되면 안 됩니다")
	}
}
