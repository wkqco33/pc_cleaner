package scanner

import (
	"os"
	"path/filepath"
	"time"
)

func darwinItems() []CacheItem {
	home, _ := os.UserHomeDir()
	tmpDir := os.Getenv("TMPDIR")
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}

	return []CacheItem{
		{
			Name:     "시스템 사용자 캐시",
			Path:     filepath.Join(home, "Library", "Caches"),
			Type:     TypeDir,
			Category: "시스템",
		},
		{
			Name:     "사용자 임시 파일 ($TMPDIR)",
			Path:     filepath.Clean(tmpDir),
			Type:     TypeDir,
			Category: "시스템",
			MinAge:   24 * time.Hour,
		},
		{
			Name:     "/tmp 임시 파일",
			Path:     "/tmp",
			Type:     TypeDir,
			Category: "시스템",
			MinAge:   24 * time.Hour,
		},
		{
			Name:     "앱 로그",
			Path:     filepath.Join(home, "Library", "Logs"),
			Type:     TypeDir,
			Category: "시스템",
		},
		{
			Name:     "Xcode DerivedData",
			Path:     filepath.Join(home, "Library", "Developer", "Xcode", "DerivedData"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "iOS 시뮬레이터 캐시",
			Path:     filepath.Join(home, "Library", "Developer", "CoreSimulator", "Caches"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "Swift Package 캐시",
			Path:     filepath.Join(home, "Library", "Caches", "org.swift.swiftpm"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "Trash",
			Path:     filepath.Join(home, ".Trash"),
			Type:     TypeDir,
			Category: "시스템",
		},
	}
}
