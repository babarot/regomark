//go:build unix

package judge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/regomark/internal/policy"
)

func TestRunCanceled(t *testing.T) {
	tests := []struct {
		name   string
		script string
	}{
		{"the command runs", `sleep 60 & echo $$ $! >"$PIDS.tmp"; mv "$PIDS.tmp" "$PIDS"; wait`},
		// The child holds the output open, so the answer is still awaited
		{"only its child runs", `sleep 60 & echo $! >"$PIDS.tmp"; mv "$PIDS.tmp" "$PIDS"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			pids := filepath.Join(dir, "pids")
			t.Setenv("PIDS", pids)
			t.Setenv("RUNS", filepath.Join(dir, "runs"))
			j := &Judge{
				Command:  []string{"sh", "-c", `echo run >>"$RUNS"; ` + tt.script},
				Dir:      dir,
				Parallel: 1,
				Timeout:  time.Minute,
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			qs := []policy.Question{question(t, "a", 2), question(t, "b", 2)}
			go func() {
				_, _, err := j.Run(ctx, qs, map[string][]byte{"docs/a.md": []byte(src)})
				done <- err
			}()
			var running []int
			waitFor(t, "the command to start", func() bool {
				b, err := os.ReadFile(pids)
				if err != nil {
					return false
				}
				for f := range strings.FieldsSeq(string(b)) {
					pid, err := strconv.Atoi(f)
					if err != nil {
						t.Fatal(err)
					}
					running = append(running, pid)
				}
				return true
			})
			t.Cleanup(func() {
				for _, pid := range running {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			})
			if tt.name == "only its child runs" {
				// Let the command itself end and be waited for
				time.Sleep(500 * time.Millisecond)
			}

			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("err = %v, want context.Canceled", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("Run did not return")
			}
			for _, pid := range running {
				waitFor(t, "process "+strconv.Itoa(pid)+" to end", func() bool {
					return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
				})
			}
			// The question that waited for its turn is not asked
			if b, _ := os.ReadFile(filepath.Join(dir, "runs")); string(b) != "run\n" {
				t.Errorf("runs = %q, want one", b)
			}
		})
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
