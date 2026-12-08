package scanner

import (
	"time"
)

func darwinItems() []CacheItem {
	return darwinItemsFor(LocalEnv())
}

func darwinItemsFor(env TargetEnv) []CacheItem {
	home := env.HomeDir
	tmpDir := env.TempDir
	if tmpDir == "" {
		tmpDir = "/tmp"
	}
	join := func(elem ...string) string { return joinTargetPath("darwin", elem...) }

	return []CacheItem{
		{
			Name:     "시스템 사용자 캐시",
			Path:     join(home, "Library", "Caches"),
			Type:     TypeDir,
			Category: "시스템",
		},
		{
			Name:     "사용자 임시 파일 ($TMPDIR)",
			Path:     cleanTargetPath("darwin", tmpDir),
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
			Path:     join(home, "Library", "Logs"),
			Type:     TypeDir,
			Category: "시스템",
		},
		{
			Name:     "Xcode DerivedData",
			Path:     join(home, "Library", "Developer", "Xcode", "DerivedData"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "iOS 시뮬레이터 캐시",
			Path:     join(home, "Library", "Developer", "CoreSimulator", "Caches"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "Swift Package 캐시",
			Path:     join(home, "Library", "Caches", "org.swift.swiftpm"),
			Type:     TypeDir,
			Category: "개발 도구",
		},
		{
			Name:     "Trash",
			Path:     join(home, ".Trash"),
			Type:     TypeDir,
			Category: "시스템",
		},
	}
}
