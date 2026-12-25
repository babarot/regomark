//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain makes the test binary regomark itself when a test starts it so,
// for the tests to send it real signals.
func TestMain(m *testing.M) {
	if os.Getenv("REGOMARK_TEST_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

const askPolicy = `package m

schema_version := 4

rule_ids := {"Q"}

questions contains {"id": "q", "path": doc.path, "line": 1, "blocks": [doc.blocks[0]], "ask": "Is the title clear?"} if {
	some doc in input.documents
}

warn contains {"rule": "Q", "path": j.path, "line": j.line, "message": j.status} if {
	some j in input.judgments
}
`

// slowPolicy says on standard error that it is being evaluated, and then
// takes far longer than a test waits.
const slowPolicy = `package m

schema_version := 4

rule_ids := {"Q"}

deny contains {"rule": "Q", "path": "docs/a.md", "line": 1, "message": "m"} if {
	print("evaluating")
	ns := numbers.range(1, 100000)
	some a in ns
	some b in ns
	a + b == -1
}
`

// stuckPolicy spends its time inside one call of a built-in function, which
// does not notice that the evaluation is canceled.
const stuckPolicy = `package m

schema_version := 4

rule_ids := {"Q"}

deny contains {"rule": "Q", "path": "docs/a.md", "line": 1, "message": "m"} if {
	print("evaluating")
	n := sprintf("%d", [bits.lsh(1, 300000000)])
	print("evaluated")
	n == ""
}
`

const judgeScript = `sleep 60 &
echo $$ $! >pids.tmp
mv pids.tmp pids
wait
`

func TestInterrupt(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run("judge "+sig.String(), func(t *testing.T) {
			dir := repo(t, askPolicy)
			p := start(t, dir, "", "check", "--judge")
			pids := filepath.Join(dir, "pids")
			waitFor(t, "the judge", func() bool { _, err := os.Stat(pids); return err == nil })
			b, err := os.ReadFile(pids)
			if err != nil {
				t.Fatal(err)
			}
			var judge []int
			for f := range strings.FieldsSeq(string(b)) {
				pid, err := strconv.Atoi(f)
				if err != nil {
					t.Fatal(err)
				}
				judge = append(judge, pid)
				t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			}
			p.signal(t, sig)
			p.wantInterrupted(t)
			for _, pid := range judge {
				waitFor(t, "the judge to end", func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) })
			}
		})
		t.Run("evaluation "+sig.String(), func(t *testing.T) {
			p := start(t, repo(t, slowPolicy), "", "check")
			waitFor(t, "the evaluation", func() bool { return strings.Contains(p.stderr(t), "evaluating") })
			p.signal(t, sig)
			p.wantInterrupted(t)
		})
	}
}

func TestEvalTimeout(t *testing.T) {
	const message = "regomark: evaluating the policies took longer than 2s, the limit set with --eval-timeout or REGOMARK_EVAL_TIMEOUT\n"
	for name, policy := range map[string]string{"a loop": slowPolicy, "a built-in function": stuckPolicy} {
		t.Run(name, func(t *testing.T) {
			p := start(t, repo(t, policy), "", "check", "--eval-timeout", "2s")
			if code := p.wait(t); code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if out := read(t, p.out); len(out) > 0 {
				t.Errorf("stdout = %q, want nothing", out)
			}
			// All of it: nothing the evaluation prints comes after the error,
			// and in a test with -race, no data race is reported
			if msg := p.stderr(t); msg != "evaluating\n"+message {
				t.Errorf("stderr = %q", msg)
			}
		})
		t.Run(name+", interrupted", func(t *testing.T) {
			p := start(t, repo(t, policy), "", "check", "--eval-timeout", "1m")
			waitFor(t, "the evaluation", func() bool { return strings.Contains(p.stderr(t), "evaluating") })
			p.signal(t, syscall.SIGTERM)
			p.wantInterrupted(t)
		})
	}
	// The judge takes longer than the limit, which is not for it
	t.Run("a slow judge", func(t *testing.T) {
		dir := repo(t, askPolicy)
		write(t, filepath.Join(dir, "judge.sh"), `sleep 4; echo '{"verdict":"no","reason":"r","evidence_line":0}'`)
		p := start(t, dir, "", "check", "--judge", "--eval-timeout", "3s")
		if code := p.wait(t); code != 0 {
			t.Errorf("exit code = %d, want 0", code)
		}
		if msg := p.stderr(t); !strings.Contains(msg, "1 asked, 0 failed") {
			t.Errorf("stderr = %q", msg)
		}
	})
}

// Nobody reads the output, so writing it never ends by itself.
func TestInterruptBlockedOutput(t *testing.T) {
	dir := repo(t, askPolicy)
	write(t, filepath.Join(dir, "docs", "a.md"), "# One\n\n"+strings.Repeat("- item\n\n", 50000))
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p := startTo(t, dir, w, "", "dump")
	w.Close()
	// The first byte says that the output is being written
	if _, err := r.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	p.signal(t, syscall.SIGTERM)
	if code := p.wait(t); code != 130 {
		t.Errorf("exit code = %d, want 130", code)
	}
}

// A shell script starts a command in the background with SIGINT ignored, for
// Ctrl-C to leave it running.
func TestInterruptIgnored(t *testing.T) {
	p := start(t, repo(t, slowPolicy), `trap "" INT; `, "check")
	waitFor(t, "the evaluation", func() bool { return strings.Contains(p.stderr(t), "evaluating") })
	p.signal(t, syscall.SIGINT)
	select {
	case <-p.done:
		t.Fatalf("ended on an ignored SIGINT: %v", p.cmd.ProcessState)
	case <-time.After(500 * time.Millisecond):
	}
	p.signal(t, syscall.SIGTERM)
	p.wantInterrupted(t)
}

type process struct {
	cmd     *exec.Cmd
	out     string // the file of its standard output, if any
	errFile string
	done    chan struct{}
}

// start runs regomark with its output to a file, after the shell commands in
// setup.
func start(t *testing.T, dir, setup string, args ...string) *process {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	p := startTo(t, dir, out, setup, args...)
	p.out = out.Name()
	return p
}

func startTo(t *testing.T, dir string, stdout *os.File, setup string, args ...string) *process {
	t.Helper()
	// Handled here, SIGINT is back to its default in what the test starts,
	// even when the tests themselves run with it ignored
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	t.Cleanup(func() { signal.Stop(c) })

	stderr, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	cmd := exec.Command("sh", append([]string{"-c", setup + `exec "$0" "$@"`, os.Args[0]}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "REGOMARK_TEST_MAIN=1", "REGOMARK_JUDGE=", "REGOMARK_EVAL_TIMEOUT=")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &process{cmd: cmd, errFile: stderr.Name(), done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.done
	})
	return p
}

// signal sends sig to the process group, as a terminal does on Ctrl-C.
func (p *process) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(-p.cmd.Process.Pid, sig); err != nil {
		t.Fatal(err)
	}
}

func (p *process) wait(t *testing.T) int {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		t.Fatal("regomark did not end")
	}
	return p.cmd.ProcessState.ExitCode() // -1 when a signal ended it
}

func (p *process) wantInterrupted(t *testing.T) {
	t.Helper()
	if code := p.wait(t); code != 130 {
		t.Errorf("exit code = %d, want 130", code)
	}
	if out := read(t, p.out); len(out) > 0 {
		t.Errorf("stdout = %q, want nothing", out)
	}
	if msg := p.stderr(t); !strings.HasSuffix(msg, "regomark: interrupted\n") {
		t.Errorf("stderr = %q", msg)
	}
}

func (p *process) stderr(t *testing.T) string {
	t.Helper()
	return string(read(t, p.errFile))
}

func repo(t *testing.T, policy string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	write(t, filepath.Join(dir, "docs", "a.md"), "# One\n")
	write(t, filepath.Join(dir, "policy", "m.rego"), policy)
	write(t, filepath.Join(dir, "judge.sh"), judgeScript)
	write(t, filepath.Join(dir, ".regomark.yaml"), "documents: docs\npolicy: policy\nentrypoint: m\njudge:\n  command: [sh, judge.sh]\n  cache: .cache\n")
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, name, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
