package scanner

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// TargetEnv describes the target host OS and user environment for scanning.
type TargetEnv struct {
	GOOS         string
	HomeDir      string
	TempDir      string
	IsElevated   bool
	LocalAppData string // Windows only
	WinTemp      string // Windows only
}

// LocalEnv captures the current host's environment.
func LocalEnv() TargetEnv {
	home, _ := os.UserHomeDir()
	tmpDir := os.Getenv("TMPDIR")
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	winTemp := os.Getenv("TEMP")
	if winTemp == "" && localAppData != "" {
		winTemp = filepath.Join(localAppData, "Temp")
	}
	return TargetEnv{
		GOOS:         runtime.GOOS,
		HomeDir:      home,
		TempDir:      tmpDir,
		IsElevated:   isElevated(),
		LocalAppData: localAppData,
		WinTemp:      winTemp,
	}
}

// Backend abstracts scanning and disk usage queries for local or remote hosts.
type Backend interface {
	Env() TargetEnv
	Scan(items []CacheItem) []ScanResult
	DiskUsage(path string) (DiskInfo, error)
}

// LocalBackend executes scans and disk queries on the local host.
type LocalBackend struct{}

// NewLocalBackend returns a Backend operating on the local machine.
func NewLocalBackend() *LocalBackend {
	return &LocalBackend{}
}

func (b *LocalBackend) Env() TargetEnv {
	return LocalEnv()
}

func (b *LocalBackend) Scan(items []CacheItem) []ScanResult {
	return Scan(items)
}

func (b *LocalBackend) DiskUsage(path string) (DiskInfo, error) {
	return GetDiskUsage(path)
}

// joinTargetPath joins path elements using the separator conventions of goos.
func joinTargetPath(goos string, elem ...string) string {
	if goos == "windows" {
		cleaned := make([]string, 0, len(elem))
		for _, e := range elem {
			if e != "" {
				cleaned = append(cleaned, strings.TrimRight(e, `\/`))
			}
		}
		return strings.Join(cleaned, `\`)
	}
	return path.Join(elem...)
}

// cleanTargetPath normalizes a path according to goos conventions.
func cleanTargetPath(goos, p string) string {
	if goos == "windows" {
		return strings.ReplaceAll(filepath.Clean(p), "/", `\`)
	}
	return path.Clean(p)
}
