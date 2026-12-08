// Package remote implements SSH-based scanning and cleaning for remote POSIX hosts.
package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/wkqco33/pc_cleaner/internal/cleaner"
	"github.com/wkqco33/pc_cleaner/internal/scanner"
	"github.com/wkqco33/wcli/rich"
)

const defaultConnectTimeout = 10

// Options configures an SSH connection to a remote host.
type Options struct {
	Host           string
	Port           int
	IdentityFile   string
	ConnectTimeout int
}

// SSHRunner executes a POSIX shell script on a remote host via SSH.
type SSHRunner interface {
	Run(ctx context.Context, opts Options, script string) (stdout string, stderr string, err error)
}

// ExecSSHRunner invokes the system `ssh` binary.
type ExecSSHRunner struct{}

func (r *ExecSSHRunner) Run(ctx context.Context, opts Options, script string) (string, string, error) {
	args, err := buildSSHArgs(opts)
	if err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = strings.NewReader(script)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func buildSSHArgs(opts Options) ([]string, error) {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		return nil, fmt.Errorf("SSH 호스트가 비어 있습니다")
	}
	if strings.HasPrefix(host, "-") {
		return nil, fmt.Errorf("유효하지 않은 SSH 호스트입니다: %q", host)
	}
	if strings.ContainsAny(host, " \t\r\n;|&$`\\\"'") {
		return nil, fmt.Errorf("SSH 호스트에 허용되지 않은 문자가 포함되어 있습니다: %q", host)
	}

	timeout := opts.ConnectTimeout
	if timeout <= 0 {
		timeout = defaultConnectTimeout
	}

	args := []string{
		"-o", "BatchMode=yes",
		"-o", fmt.Sprintf("ConnectTimeout=%d", timeout),
	}
	if opts.Port > 0 {
		args = append(args, "-p", strconv.Itoa(opts.Port))
	}
	if id := strings.TrimSpace(opts.IdentityFile); id != "" {
		args = append(args, "-i", id)
	}
	args = append(args, "--", host, "sh", "-s")
	return args, nil
}

// shellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellQuoteGlob quotes literal segments while leaving *, ?, and [...] unquoted
// so POSIX shell pathname expansion works even when parent paths contain spaces.
func shellQuoteGlob(pattern string) string {
	var b strings.Builder
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			b.WriteString(shellQuote(lit.String()))
			lit.Reset()
		}
	}
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		if ch == '*' || ch == '?' || ch == '[' {
			flush()
			b.WriteByte(ch)
		} else {
			lit.WriteByte(ch)
		}
	}
	flush()
	if b.Len() == 0 {
		return "''"
	}
	return b.String()
}

// SSHBackend implements both scanner.Backend and cleaner.Backend over SSH.
type SSHBackend struct {
	runner SSHRunner
	opts   Options
	env    scanner.TargetEnv
}

// NewSSHBackend probes the remote host environment and returns an initialized SSHBackend.
func NewSSHBackend(ctx context.Context, runner SSHRunner, opts Options) (*SSHBackend, error) {
	if runner == nil {
		runner = &ExecSSHRunner{}
	}
	probeScript := `printf '%s\t%s\t%s\t%s\n' "$(uname -s)" "$HOME" "${TMPDIR:-/tmp}" "$(id -u)"`
	stdout, stderr, err := runner.Run(ctx, opts, probeScript)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg != "" {
			return nil, fmt.Errorf("SSH 연결 실패 (%s): %w: %s", opts.Host, err, msg)
		}
		return nil, fmt.Errorf("SSH 연결 실패 (%s): %w", opts.Host, err)
	}

	line := strings.TrimSpace(stdout)
	parts := strings.Split(line, "\t")
	if len(parts) < 4 {
		return nil, fmt.Errorf("원격 환경 응답 형식이 올바르지 않습니다: %q", line)
	}

	var goos string
	switch strings.ToLower(strings.TrimSpace(parts[0])) {
	case "linux":
		goos = "linux"
	case "darwin":
		goos = "darwin"
	default:
		return nil, fmt.Errorf("지원하지 않는 원격 OS입니다: %s (Linux/macOS만 지원)", parts[0])
	}

	env := scanner.TargetEnv{
		GOOS:       goos,
		HomeDir:    strings.TrimSpace(parts[1]),
		TempDir:    strings.TrimSpace(parts[2]),
		IsElevated: strings.TrimSpace(parts[3]) == "0",
	}

	return &SSHBackend{
		runner: runner,
		opts:   opts,
		env:    env,
	}, nil
}

// Host returns the configured remote host string.
func (b *SSHBackend) Host() string {
	return b.opts.Host
}

func (b *SSHBackend) Env() scanner.TargetEnv {
	return b.env
}

func (b *SSHBackend) DiskUsage(targetPath string) (scanner.DiskInfo, error) {
	if targetPath == "" {
		targetPath = b.env.HomeDir
		if targetPath == "" {
			targetPath = "/"
		}
	}
	script := "df -kP " + shellQuote(targetPath)
	stdout, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil {
		return scanner.DiskInfo{}, fmt.Errorf("원격 디스크 조회 실패: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return parseDfKP(stdout)
}

func parseDfKP(out string) (scanner.DiskInfo, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 {
		return scanner.DiskInfo{}, fmt.Errorf("df 출력이 예상보다 짧습니다: %q", out)
	}
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 4 {
		return scanner.DiskInfo{}, fmt.Errorf("df 필드 파싱 실패: %q", lines[len(lines)-1])
	}
	totalKB, err1 := strconv.ParseUint(fields[1], 10, 64)
	usedKB, err2 := strconv.ParseUint(fields[2], 10, 64)
	availKB, err3 := strconv.ParseUint(fields[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return scanner.DiskInfo{}, fmt.Errorf("df 숫자 파싱 실패: %q", lines[len(lines)-1])
	}
	var freeKB uint64
	if totalKB > usedKB {
		freeKB = totalKB - usedKB
	}
	return scanner.DiskInfo{
		Total:     totalKB * 1024,
		Free:      freeKB * 1024,
		Available: availKB * 1024,
	}, nil
}

func (b *SSHBackend) Scan(items []scanner.CacheItem) []scanner.ScanResult {
	results := make([]scanner.ScanResult, len(items))
	for i, item := range items {
		results[i] = scanner.ScanResult{Item: item}
		if item.RequiresAdmin && !b.env.IsElevated {
			results[i].NeedsAdmin = true
		}
	}
	if len(items) == 0 {
		return results
	}

	script := buildScanScript(items)
	stdout, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil && strings.TrimSpace(stdout) == "" {
		scanErr := fmt.Errorf("원격 스캔 실패: %w (%s)", err, strings.TrimSpace(stderr))
		for i := range results {
			results[i].Error = scanErr
		}
		return results
	}

	parseScanOutput(stdout, results)
	return results
}

func buildScanScript(items []scanner.CacheItem) string {
	var b strings.Builder
	b.WriteString("LC_ALL=C\n")
	for i, item := range items {
		switch item.Type {
		case scanner.TypeCommand:
			if len(item.Command) == 0 {
				fmt.Fprintf(&b, "printf '%d\\tERR\\t0\\t명령어가 비어 있습니다\\n'\n", i)
				continue
			}
			cmd0 := shellQuote(item.Command[0])
			fmt.Fprintf(&b, "if command -v %s >/dev/null 2>&1; then printf '%d\\tOK\\t-1\\n'; else printf '%d\\tERR\\t0\\t명령어를 찾을 수 없습니다: %s\\n'; fi\n",
				cmd0, i, i, strings.ReplaceAll(item.Command[0], "'", ""))

		case scanner.TypeGlob:
			globExpr := shellQuoteGlob(item.Path)
			fmt.Fprintf(&b, "found=0; total=0; for m in %s; do [ -e \"$m\" ] || continue; found=1; if [ -d \"$m\" ]; then kb=$(du -sk \"$m\" 2>/dev/null | awk 'NR==1{print $1+0}'); total=$((total + kb * 1024)); else sz=$(ls -ln \"$m\" 2>/dev/null | awk 'NR==1{print $5+0}'); total=$((total + sz)); fi; done; if [ \"$found\" -eq 1 ]; then printf '%d\\tOK\\t%%s\\n' \"$total\"; else printf '%d\\tMISSING\\t0\\n'; fi\n",
				globExpr, i, i)

		default: // TypeDir
			q := shellQuote(item.Path)
			if item.MinAge > 0 {
				mins := int(math.Ceil(item.MinAge.Minutes()))
				fmt.Fprintf(&b, "if [ ! -e %s ]; then printf '%d\\tMISSING\\t0\\n'; elif [ -d %s ]; then sz=$(find %s -type f -mmin +%d -exec ls -ln {} + 2>/dev/null | awk '{s+=$5} END{print s+0}'); printf '%d\\tOK\\t%%s\\n' \"$sz\"; else sz=$(ls -ln %s 2>/dev/null | awk 'NR==1{print $5+0}'); printf '%d\\tOK\\t%%s\\n' \"$sz\"; fi\n",
					q, i, q, q, mins, i, q, i)
			} else {
				fmt.Fprintf(&b, "if [ ! -e %s ]; then printf '%d\\tMISSING\\t0\\n'; elif [ -d %s ]; then kb=$(du -sk %s 2>/dev/null | awk 'NR==1{print $1+0}'); printf '%d\\tOK\\t%%s\\n' \"$((kb * 1024))\"; else sz=$(ls -ln %s 2>/dev/null | awk 'NR==1{print $5+0}'); printf '%d\\tOK\\t%%s\\n' \"$sz\"; fi\n",
					q, i, q, q, i, q, i)
			}
		}
	}
	return b.String()
}

func parseScanOutput(stdout string, results []scanner.ScanResult) {
	for _, raw := range strings.Split(stdout, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 3 {
			continue
		}
		idx, err := strconv.Atoi(parts[0])
		if err != nil || idx < 0 || idx >= len(results) {
			continue
		}
		status := parts[1]
		size, _ := strconv.ParseInt(parts[2], 10, 64)
		switch status {
		case "OK":
			results[idx].Exists = true
			results[idx].Size = size
		case "MISSING":
			results[idx].Exists = false
			results[idx].Size = 0
		case "ERR":
			msg := "원격 스캔 오류"
			if len(parts) == 4 && parts[3] != "" {
				msg = parts[3]
			}
			results[idx].Error = fmt.Errorf("%s", msg)
		}
	}
}

func (b *SSHBackend) CleanTo(out io.Writer, results []scanner.ScanResult, dryRun bool) []cleaner.Result {
	if out == nil {
		out = io.Discard
	}
	var cleaned []cleaner.Result

	for _, r := range results {
		if !r.Exists || r.Error != nil {
			continue
		}
		res := cleaner.Result{Item: r.Item}

		if dryRun {
			rich.Fprintln(out, "  [dim]→[/dim] [dry-run] %s", r.Item.Name)
			res.Success = true
			res.Freed = r.Size
			cleaned = append(cleaned, res)
			continue
		}

		if err := cleaner.ValidateTargetFor(r.Item, b.env.HomeDir, b.env.GOOS); err != nil {
			res.Error = err
			rich.Fprintln(out, "  [red]✗[/red] %s: %v", r.Item.Name, res.Error)
			cleaned = append(cleaned, res)
			continue
		}

		switch r.Item.Type {
		case scanner.TypeCommand:
			if err := cleaner.ValidateCommand(r.Item.Command); err != nil {
				res.Error = err
			} else {
				res.Success, res.Error = b.execRemoteCommand(r.Item.Command)
			}
		case scanner.TypeGlob:
			res.Freed, res.Error = b.cleanRemoteGlob(r.Item.Path, r.Size)
			res.Success = res.Error == nil
		default: // TypeDir
			if r.Item.MinAge > 0 {
				res.Freed, res.Error = b.cleanRemoteDirMinAge(r.Item.Path, r.Item.MinAge, r.Size)
			} else {
				res.Freed, res.Error = b.cleanRemoteDir(r.Item.Path, r.Size)
			}
			res.Success = res.Error == nil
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

func (b *SSHBackend) execRemoteCommand(args []string) (bool, error) {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	script := strings.Join(quoted, " ")
	stdout, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil {
		return false, fmt.Errorf("%w\n%s%s", err, stdout, stderr)
	}
	return true, nil
}

func (b *SSHBackend) cleanRemoteDir(dir string, estimatedSize int64) (int64, error) {
	q := shellQuote(dir)
	script := fmt.Sprintf("if [ -d %s ]; then find %s -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +; fi", q, q)
	_, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil {
		return 0, fmt.Errorf("원격 삭제 실패: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return estimatedSize, nil
}

func (b *SSHBackend) cleanRemoteDirMinAge(dir string, minAge time.Duration, estimatedSize int64) (int64, error) {
	q := shellQuote(dir)
	mins := int(math.Ceil(minAge.Minutes()))
	script := fmt.Sprintf(
		"if [ -d %s ]; then find %s -type f -mmin +%d -exec rm -f -- {} +; find %s -mindepth 1 -type d -empty -mmin +%d -exec rmdir -- {} + 2>/dev/null || true; fi",
		q, q, mins, q, mins,
	)
	_, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil {
		return 0, fmt.Errorf("원격 MinAge 삭제 실패: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return estimatedSize, nil
}

func (b *SSHBackend) cleanRemoteGlob(pattern string, estimatedSize int64) (int64, error) {
	globExpr := shellQuoteGlob(pattern)
	script := fmt.Sprintf(
		"for m in %s; do [ -e \"$m\" ] || continue; if [ -d \"$m\" ]; then find \"$m\" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +; else rm -f -- \"$m\"; fi; done",
		globExpr,
	)
	_, stderr, err := b.runner.Run(context.Background(), b.opts, script)
	if err != nil {
		return 0, fmt.Errorf("원격 Glob 삭제 실패: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return estimatedSize, nil
}
