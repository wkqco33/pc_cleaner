package remote

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wkqco33/pc_cleaner/internal/cleaner"
	"github.com/wkqco33/pc_cleaner/internal/scanner"
)

type fakeSSHRunner struct {
	calls   []fakeCall
	handler func(ctx context.Context, opts Options, script string) (string, string, error)
}

type fakeCall struct {
	opts   Options
	script string
}

func (f *fakeSSHRunner) Run(ctx context.Context, opts Options, script string) (string, string, error) {
	f.calls = append(f.calls, fakeCall{opts: opts, script: script})
	if f.handler != nil {
		return f.handler(ctx, opts, script)
	}
	return "", "", nil
}

func TestBuildSSHArgs_RejectsInvalidHost(t *testing.T) {
	badHosts := []string{"", "   ", "-oProxyCommand=id", "user@host;rm -rf /", "host\nname"}
	for _, h := range badHosts {
		if _, err := buildSSHArgs(Options{Host: h}); err == nil {
			t.Errorf("위험한 호스트 %q 가 허용되었습니다", h)
		}
	}
}

func TestBuildSSHArgs_ValidOptions(t *testing.T) {
	args, err := buildSSHArgs(Options{
		Host:           "alice@example.com",
		Port:           2222,
		IdentityFile:   "/home/alice/.ssh/id_ed25519",
		ConnectTimeout: 15,
	})
	if err != nil {
		t.Fatalf("유효한 옵션 실패: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"BatchMode=yes", "ConnectTimeout=15", "-p 2222", "-i /home/alice/.ssh/id_ed25519", "-- alice@example.com sh -s"} {
		if !strings.Contains(joined, want) {
			t.Errorf("SSH 인자에 %q 누락: %s", want, joined)
		}
	}
}

func TestShellQuoteGlob(t *testing.T) {
	got := shellQuoteGlob("/home/my user/.cache/google-chrome/*/Cache")
	want := "'/home/my user/.cache/google-chrome/'*'/Cache'"
	if got != want {
		t.Errorf("shellQuoteGlob 불일치: got %q, want %q", got, want)
	}
}

func TestNewSSHBackend_DetectsLinuxAndDarwin(t *testing.T) {
	runner := &fakeSSHRunner{
		handler: func(_ context.Context, _ Options, _ string) (string, string, error) {
			return "Linux\t/home/ubuntu\t/tmp\t1000\n", "", nil
		},
	}

	b, err := NewSSHBackend(context.Background(), runner, Options{Host: "ubuntu@srv"})
	if err != nil {
		t.Fatalf("NewSSHBackend 실패: %v", err)
	}
	env := b.Env()
	if env.GOOS != "linux" || env.HomeDir != "/home/ubuntu" || env.TempDir != "/tmp" || env.IsElevated {
		t.Errorf("TargetEnv 불일치: %+v", env)
	}
}

func TestNewSSHBackend_RejectsUnsupportedOS(t *testing.T) {
	runner := &fakeSSHRunner{
		handler: func(_ context.Context, _ Options, _ string) (string, string, error) {
			return "MINGW64_NT-10.0\t/c/Users/bob\t/tmp\t1000\n", "", nil
		},
	}

	if _, err := NewSSHBackend(context.Background(), runner, Options{Host: "bob@win"}); err == nil {
		t.Error("지원하지 않는 원격 OS에 대해 에러를 반환해야 합니다")
	}
}

func TestSSHBackend_ScanBatch(t *testing.T) {
	callIdx := 0
	runner := &fakeSSHRunner{
		handler: func(_ context.Context, _ Options, _ string) (string, string, error) {
			callIdx++
			if callIdx == 1 {
				return "Linux\t/home/ubuntu\t/tmp\t1000\n", "", nil
			}
			// idx \t status \t size
			return "0\tOK\t2048\n1\tMISSING\t0\n2\tOK\t-1\n3\tERR\t0\t명령어를 찾을 수 없습니다: journalctl\n", "", nil
		},
	}

	b, err := NewSSHBackend(context.Background(), runner, Options{Host: "ubuntu@srv"})
	if err != nil {
		t.Fatal(err)
	}

	items := []scanner.CacheItem{
		{Name: "pip 캐시", Path: "/home/ubuntu/.cache/pip", Type: scanner.TypeDir, Category: "Python"},
		{Name: "npm 캐시", Path: "/home/ubuntu/.npm/_cacache", Type: scanner.TypeDir, Category: "Node.js"},
		{Name: "Docker", Command: []string{"docker", "system", "prune", "-f"}, Type: scanner.TypeCommand, Category: "Docker"},
		{Name: "Journald", Command: []string{"journalctl", "--vacuum-size=100M"}, Type: scanner.TypeCommand, Category: "시스템"},
	}

	res := b.Scan(items)
	if len(res) != 4 {
		t.Fatalf("결과 개수 불일치: %d", len(res))
	}
	if !res[0].Exists || res[0].Size != 2048 {
		t.Errorf("res[0] 불일치: %+v", res[0])
	}
	if res[1].Exists {
		t.Errorf("res[1]는 MISSING이어야 함: %+v", res[1])
	}
	if !res[2].Exists || res[2].Size != -1 {
		t.Errorf("res[2] 불일치: %+v", res[2])
	}
	if res[3].Error == nil {
		t.Errorf("res[3] 에러가 있어야 함: %+v", res[3])
	}
}

func TestSSHBackend_DiskUsage(t *testing.T) {
	callIdx := 0
	runner := &fakeSSHRunner{
		handler: func(_ context.Context, _ Options, _ string) (string, string, error) {
			callIdx++
			if callIdx == 1 {
				return "Linux\t/home/ubuntu\t/tmp\t1000\n", "", nil
			}
			return "Filesystem     1024-blocks      Used Available Capacity Mounted on\n/dev/sda1        100000000  40000000  60000000      40% /\n", "", nil
		},
	}

	b, err := NewSSHBackend(context.Background(), runner, Options{Host: "ubuntu@srv"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := b.DiskUsage("")
	if err != nil {
		t.Fatalf("DiskUsage 실패: %v", err)
	}
	if info.Total != 100000000*1024 || info.Available != 60000000*1024 {
		t.Errorf("DiskInfo 불일치: %+v", info)
	}
}

func TestSSHBackend_CleanTo_DryRunAndRealAndSafety(t *testing.T) {
	callIdx := 0
	runner := &fakeSSHRunner{
		handler: func(_ context.Context, _ Options, script string) (string, string, error) {
			callIdx++
			if callIdx == 1 {
				return "Linux\t/home/ubuntu\t/tmp\t1000\n", "", nil
			}
			if strings.Contains(script, "bad_cmd") {
				return "", "err", errors.New("exit 1")
			}
			return "OK\n", "", nil
		},
	}

	b, err := NewSSHBackend(context.Background(), runner, Options{Host: "ubuntu@srv"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run은 SSH 호출을 추가로 만들지 않아야 함
	var buf bytes.Buffer
	dryRes := b.CleanTo(&buf, []scanner.ScanResult{
		{Item: scanner.CacheItem{Name: "pip 캐시", Path: "/home/ubuntu/.cache/pip", Type: scanner.TypeDir}, Exists: true, Size: 1024},
	}, true)
	if len(dryRes) != 1 || !dryRes[0].Success || dryRes[0].Freed != 1024 {
		t.Fatalf("dry-run 결과 불일치: %+v", dryRes)
	}
	if callIdx != 1 {
		t.Errorf("dry-run 중 원격 실행이 발생하면 안 됩니다 (calls=%d)", callIdx)
	}

	// 2. 홈 디렉토리 전체 삭제 시도 차단
	buf.Reset()
	blocked := b.CleanTo(&buf, []scanner.ScanResult{
		{Item: scanner.CacheItem{Name: "위험", Path: "/home/ubuntu", Type: scanner.TypeDir}, Exists: true, Size: 999},
	}, false)
	if len(blocked) != 1 || blocked[0].Success || blocked[0].Error == nil {
		t.Errorf("원격 홈 디렉토리 삭제가 차단되어야 합니다: %+v", blocked)
	}

	// 3. 정상 삭제 + MinAge + Command
	buf.Reset()
	var _ cleaner.Backend = b
	cleaned := b.CleanTo(&buf, []scanner.ScanResult{
		{Item: scanner.CacheItem{Name: "pip 캐시", Path: "/home/ubuntu/.cache/pip", Type: scanner.TypeDir}, Exists: true, Size: 512},
		{Item: scanner.CacheItem{Name: "/tmp 임시 파일", Path: "/tmp", Type: scanner.TypeDir, MinAge: 24 * time.Hour}, Exists: true, Size: 256},
		{Item: scanner.CacheItem{Name: "Docker", Command: []string{"docker", "system", "prune", "-f"}, Type: scanner.TypeCommand}, Exists: true, Size: -1},
	}, false)
	if len(cleaned) != 3 {
		t.Fatalf("정리 결과 개수 불일치: %d", len(cleaned))
	}
	for i, r := range cleaned {
		if !r.Success {
			t.Errorf("cleaned[%d] 실패: %v", i, r.Error)
		}
	}
}
