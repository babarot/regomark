package cli

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/babarot/regomark/internal/version"
)

var update = flag.Bool("update", false, "rewrite the expected output of the fixtures")

// isolateGit keeps the user's and the system's git configuration, global
// excludes included, out of the tests.
func isolateGit(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// Nor may what the user chose for regomark itself
	t.Setenv("REGOMARK_JUDGE", "")
	t.Setenv(evalTimeoutEnv, "")
}

// TestFixtures runs regomark on each directory in testdata/fixtures:
//
//	repo/    the repository, laid over testdata/base; a file named gitignore
//	         becomes .gitignore, which could not be kept here as it is, and
//	         a symbolic link is copied as a link
//	args     the arguments, separated by spaces (default: check)
//	cwd      the directory to run in, relative to the repository (default: root)
//	env      environment variables to set, a KEY=VALUE per line
//	stdout   the expected standard output
//	stderr   the expected standard error
//	exit     the expected exit code
//
// go test -update rewrites stdout, stderr and exit.
func TestFixtures(t *testing.T) {
	isolateGit(t)
	dirs, err := filepath.Glob(filepath.Join("testdata", "fixtures", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("no fixtures")
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			root := t.TempDir()
			copyTree(t, filepath.Join("testdata", "base"), root)
			copyTree(t, filepath.Join(dir, "repo"), root)
			git(t, root, "init", "-q")
			git(t, root, "add", "-A")

			args := []string{"check"}
			if b, err := os.ReadFile(filepath.Join(dir, "args")); err == nil {
				args = strings.Fields(string(b))
			}
			if b, err := os.ReadFile(filepath.Join(dir, "env")); err == nil {
				for line := range strings.Lines(string(b)) {
					if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
						t.Setenv(k, v)
					}
				}
			}
			cwd := root
			if b, err := os.ReadFile(filepath.Join(dir, "cwd")); err == nil {
				cwd = filepath.Join(root, filepath.FromSlash(strings.TrimSpace(string(b))))
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), args, cwd, &stdout, &stderr)
			// The version in a SARIF log changes with every release
			out := strings.ReplaceAll(stdout.String(), `"version": "`+version.String()+`"`, `"version": "VERSION"`)

			if *update {
				write(t, filepath.Join(dir, "stdout"), out)
				write(t, filepath.Join(dir, "stderr"), stderr.String())
				write(t, filepath.Join(dir, "exit"), strconv.Itoa(code)+"\n")
				return
			}
			if want := read(t, filepath.Join(dir, "exit")); strings.TrimSpace(want) != strconv.Itoa(code) {
				t.Errorf("exit code = %d, want %s", code, strings.TrimSpace(want))
			}
			if want := read(t, filepath.Join(dir, "stdout")); out != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
			}
			if want := read(t, filepath.Join(dir, "stderr")); stderr.String() != want {
				t.Errorf("stderr:\n%s\nwant:\n%s", stderr.String(), want)
			}
		})
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.Name() == "gitignore" {
			rel = filepath.Join(filepath.Dir(rel), ".gitignore")
		}
		target := filepath.Join(dst, rel)
		if d.Type()&fs.ModeSymlink != 0 {
			// Kept as a link, broken or not
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, name, s string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunCommands(t *testing.T) {
	isolateGit(t)
	notRepo := t.TempDir()
	tests := []struct {
		args   []string
		code   int
		stdout string // a substring
		stderr string // a substring
	}{
		{[]string{"--version"}, ExitOK, "regomark 0.", ""},
		{[]string{"--version", "x"}, ExitError, "", "Usage:"},
		{[]string{"version"}, ExitError, "", `unknown command "version"`},
		{[]string{"-v"}, ExitError, "", `unknown command "-v"`},
		{nil, ExitError, "", "Usage:"},
		{[]string{"--help"}, ExitOK, "Usage:", ""},
		{[]string{"check", "-h"}, ExitOK, "Usage:\n  regomark check", ""},
		{[]string{"questions", "--help"}, ExitOK, "Usage:\n  regomark check", ""},
		{[]string{"lint"}, ExitError, "", `unknown command "lint"`},
		{[]string{"check", "--bogus"}, ExitError, "", "flag provided but not defined"},
		{[]string{"dump", "extra"}, ExitError, "", `unexpected argument "extra"`},
		{[]string{"check"}, ExitError, "", "git rev-parse --show-toplevel"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tt.args, notRepo, &stdout, &stderr)
			if code != tt.code {
				t.Errorf("exit code = %d, want %d", code, tt.code)
			}
			if !strings.Contains(stdout.String(), tt.stdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.stderr)
			}
			if n := strings.Count(stdout.String()+stderr.String(), "Usage"); n > 1 {
				t.Errorf("the usage is printed %d times", n)
			}
		})
	}
}

// What the repository says must not add lines or control characters to
// standard error, where the CI system looks for commands too.
func TestStderrHostile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such file names")
	}
	isolateGit(t)
	const cfg = "documents: docs\npolicy: .regomark/policy\nentrypoint: docs\n"
	for name, tt := range map[string]struct {
		link, config string
		want         string // at the start of standard error
	}{
		"file name": {
			link:   "docs/x\n::error::y\x1b[2K.md",
			config: cfg,
			want:   "regomark: documents: cannot read docs/x\n    \\x3a:error::y\\x1b[2K.md: no such file or directory\n",
		},
		"skip_rules": {
			config: cfg + `skip_rules: ["x\n::error::y\e[2K"]` + "\n",
			want:   "regomark: skip_rules: unknown rule ID x\n    \\x3a:error::y\\x1b[2K; the policy set declares",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			copyTree(t, filepath.Join("testdata", "base"), root)
			copyTree(t, filepath.Join("testdata", "fixtures", "policy-dangling-rego", "repo", "docs"), filepath.Join(root, "docs"))
			write(t, filepath.Join(root, ".regomark.yaml"), tt.config)
			if tt.link != "" {
				if err := os.Symlink("gone", filepath.Join(root, tt.link)); err != nil {
					t.Fatal(err)
				}
			}
			git(t, root, "init", "-q")
			git(t, root, "add", "-A")
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"check"}, root, &stdout, &stderr)
			if code != ExitError || !strings.HasPrefix(stderr.String(), tt.want) {
				t.Errorf("exit code %d, stderr %q; want it to start with %q", code, stderr.String(), tt.want)
			}
		})
	}
	t.Run("judge.command", func(t *testing.T) {
		var b bytes.Buffer
		note(&b, "regomark: judge: %s", quote([]string{"sh", "-c", "a\n::error::y\x1b[2K"}))
		if got := b.String(); strings.Contains(got, "\n    ::") || !strings.Contains(got, "\n    \\x3a:error::y\\x1b[2K'") {
			t.Errorf("got %q", got)
		}
	})
}

// A file the user names by its absolute path is not looked for in the
// repository, and neither is the default configuration somewhere else.
func TestMissingFileMessages(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	copyTree(t, filepath.Join("testdata", "base"), root)
	copyTree(t, filepath.Join("testdata", "fixtures", "policy-dangling-rego", "repo", "docs"), filepath.Join(root, "docs"))
	git(t, root, "init", "-q")
	gone := filepath.Join(root, "gone")
	check := func(want string, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), append([]string{"check"}, args...), root, &stdout, &stderr)
		if code != ExitError || stderr.String() != want {
			t.Errorf("%v: exit code %d, stderr %q; want %q", args, code, stderr.String(), want)
		}
	}
	check("regomark: --judgments: "+gone+" does not exist\n", "--judgments", gone)
	check("regomark: config: "+gone+" does not exist\n", "--config", gone)
	if err := os.Remove(filepath.Join(root, ".regomark.yaml")); err != nil {
		t.Fatal(err)
	}
	check("regomark: config: .regomark.yaml does not exist\n")
}

func TestRunInterrupted(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	copyTree(t, filepath.Join("testdata", "base"), root)
	copyTree(t, filepath.Join("testdata", "fixtures", "questions-max-questions", "repo"), root)
	git(t, root, "init", "-q")
	git(t, root, "add", "-A")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, args := range []string{"check", "check --judge", "check --format json", "dump", "dump --judge", "questions"} {
		t.Run(args, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(ctx, strings.Fields(args), root, &stdout, &stderr)
			if code != ExitInterrupted {
				t.Errorf("exit code = %d, want %d", code, ExitInterrupted)
			}
			if stdout.Len() > 0 {
				t.Errorf("stdout = %q, want nothing", stdout.String())
			}
			if stderr.String() != "regomark: interrupted\n" {
				t.Errorf("stderr = %q", stderr.String())
			}
		})
	}
}

func TestEvalTimeout(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	copyTree(t, filepath.Join("testdata", "base"), root)
	copyTree(t, filepath.Join("testdata", "fixtures", "policy-dangling-rego", "repo", "docs"), filepath.Join(root, "docs"))
	git(t, root, "init", "-q")
	const (
		timedOut = "regomark: evaluating the policies took longer than 1ns, the limit set with --eval-timeout or REGOMARK_EVAL_TIMEOUT\n"
		badFlag  = "regomark: --eval-timeout: %q is not a positive duration such as 30s\n"
		badEnv   = "regomark: REGOMARK_EVAL_TIMEOUT is %q; set it to a positive duration such as 30s, or unset it\n"
	)
	for name, tt := range map[string]struct {
		flag []string
		env  string
		want string // standard error, with exit code 2, or none
	}{
		"none":              {},
		"flag":              {flag: []string{"--eval-timeout", "1ns"}, want: timedOut},
		"environment":       {env: "1ns", want: timedOut},
		"flag over a limit": {flag: []string{"--eval-timeout", "1h"}, env: "1ns"},
		"flag over a typo":  {flag: []string{"--eval-timeout=1h"}, env: "x"},
		"no unit":           {flag: []string{"--eval-timeout", "5"}, want: fmt.Sprintf(badFlag, "5")},
		"zero":              {flag: []string{"--eval-timeout", "0s"}, want: fmt.Sprintf(badFlag, "0s")},
		"negative":          {flag: []string{"--eval-timeout", "-1s"}, want: fmt.Sprintf(badFlag, "-1s")},
		"empty":             {flag: []string{"--eval-timeout", ""}, want: fmt.Sprintf(badFlag, "")},
		"bad environment":   {env: "0s", want: fmt.Sprintf(badEnv, "0s")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(evalTimeoutEnv, tt.env)
			for _, command := range []string{"check", "dump", "questions"} {
				want := tt.want
				if command == "dump" && want == timedOut {
					want = "" // it evaluates nothing without a judge
				}
				var stdout, stderr bytes.Buffer
				code := Run(context.Background(), append([]string{command}, tt.flag...), root, &stdout, &stderr)
				if (code == ExitError) != (want != "") || stderr.String() != want {
					t.Errorf("%s: exit code %d, stderr %q; want %q", command, code, stderr.String(), want)
				}
			}
		})
	}
}

// TestConfigSymlink checks that the configuration regomark finds by itself
// must be in the repository, and that one the user names may be anywhere.
func TestConfigSymlink(t *testing.T) {
	isolateGit(t)
	const hint = "; a file given with --config may be anywhere\n"
	outside := "regomark: config: .regomark.yaml resolves to a path outside the repository" + hint
	for name, tt := range map[string]struct {
		target string // of .regomark.yaml; OUT is a directory outside
		args   []string
		want   string // standard error, with exit code 2, or none
	}{
		"outside":             {target: "OUT/config.yaml", want: outside},
		"outside, a secret":   {target: "OUT/secret", want: outside},
		"outside, not there":  {target: "OUT/gone.yaml", want: outside},
		"in .git":             {target: ".git/config.yaml", want: "regomark: config: .regomark.yaml resolves to a path in .git" + hint},
		"broken":              {target: "gone.yaml", want: "regomark: config: .regomark.yaml does not exist\n"},
		"inside":              {target: "real.yaml"},
		"named, a link":       {target: "OUT/config.yaml", args: []string{"--config", ".regomark.yaml"}},
		"named, with one =":   {target: "OUT/config.yaml", args: []string{"-config=.regomark.yaml"}},
		"named, in .git":      {target: ".git/config.yaml", args: []string{"--config", ".regomark.yaml"}},
		"named, not the link": {target: "OUT/secret", args: []string{"--config", "real.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			root, out := t.TempDir(), t.TempDir()
			copyTree(t, filepath.Join("testdata", "base"), root)
			copyTree(t, filepath.Join("testdata", "fixtures", "policy-dangling-rego", "repo", "docs"), filepath.Join(root, "docs"))
			git(t, root, "init", "-q")
			def := filepath.Join(root, ".regomark.yaml")
			cfg := read(t, def)
			if err := os.Remove(def); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(root, "real.yaml"), cfg)
			write(t, filepath.Join(root, ".git", "config.yaml"), cfg)
			write(t, filepath.Join(out, "config.yaml"), cfg)
			write(t, filepath.Join(out, "secret"), "s3cret: x\n")
			if err := os.Symlink(strings.Replace(tt.target, "OUT", out, 1), def); err != nil {
				t.Fatal(err)
			}
			for _, command := range []string{"check", "dump", "questions"} {
				var stdout, stderr bytes.Buffer
				code := Run(context.Background(), append([]string{command}, tt.args...), root, &stdout, &stderr)
				if tt.want == "" {
					if code == ExitError {
						t.Errorf("%s: exit code %d: %s", command, code, stderr.String())
					}
					continue
				}
				if code != ExitError || stderr.String() != tt.want {
					t.Errorf("%s: exit code %d, stderr %q; want %q", command, code, stderr.String(), tt.want)
				}
			}
		})
	}
}
