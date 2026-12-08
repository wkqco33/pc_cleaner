package scanner

import (
	"time"
)

func linuxItems() []CacheItem {
	return linuxItemsFor(LocalEnv())
}

func linuxItemsFor(env TargetEnv) []CacheItem {
	cache := joinTargetPath("linux", env.HomeDir, ".cache")
	join := func(elem ...string) string { return joinTargetPath("linux", elem...) }

	return []CacheItem{
		{
			Name:     "Thumbnail 캐시",
			Path:     join(cache, "thumbnails"),
			Type:     TypeDir,
			Category: "시스템",
		},
		{
			Name:     "/tmp 임시 파일",
			Path:     "/tmp",
			Type:     TypeDir,
			Category: "시스템",
			MinAge:   24 * time.Hour,
		},
		{
			Name:     "/var/tmp 임시 파일",
			Path:     "/var/tmp",
			Type:     TypeDir,
			Category: "시스템",
			MinAge:   7 * 24 * time.Hour,
		},
		{
			Name:     "Journald 로그 정리",
			Command:  []string{"journalctl", "--vacuum-size=100M"},
			Type:     TypeCommand,
			Category: "시스템",
		},
		// --- 브라우저 (프로필별 캐시) ---
		{
			Name:     "Chrome 캐시",
			Path:     join(cache, "google-chrome", "*", "Cache"),
			Type:     TypeGlob,
			Category: "브라우저",
		},
		{
			Name:     "Chromium 캐시",
			Path:     join(cache, "chromium", "*", "Cache"),
			Type:     TypeGlob,
			Category: "브라우저",
		},
		{
			Name:     "Firefox 캐시",
			Path:     join(cache, "mozilla", "firefox", "*", "cache2"),
			Type:     TypeGlob,
			Category: "브라우저",
		},
	}
}
