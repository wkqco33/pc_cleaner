//go:build !windows

package scanner_test

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkqco33/pc_cleaner/internal/scanner"
)

// TestScanItem_DirWithMinAge_SkipsSocket: 유닉스 소켓은 MinAge 스캔에서 제외되어야 함
func TestScanItem_DirWithMinAge_SkipsSocket(t *testing.T) {
	dir := t.TempDir()
	sockDir := filepath.Join(dir, "sockdir")
	if err := os.Mkdir(sockDir, 0755); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(sockDir, "agent.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(sockPath, oldTime, oldTime)

	item := scanner.CacheItem{
		Name:   "임시 파일",
		Path:   dir,
		Type:   scanner.TypeDir,
		MinAge: 24 * time.Hour,
	}

	r := scanner.Scan([]scanner.CacheItem{item})[0]
	if r.Size != 0 {
		t.Errorf("소켓 파일은 크기 계산에서 제외되어야 합니다: 실제 %d", r.Size)
	}
}
