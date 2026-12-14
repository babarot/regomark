package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func isolateGit(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRoot(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	run(t, root, "init", "-q")
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Root(sub)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Root = %s, want %s", got, want)
	}
}

func TestRootOutsideRepository(t *testing.T) {
	isolateGit(t)
	if _, err := Root(t.TempDir()); err == nil {
		t.Error("Root succeeded outside a repository")
	}
}

func TestIgnored(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	run(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, ".gitignore"), "build/\n*.log\n日本語.md\n")
	writeFile(t, filepath.Join(root, "build", "out.txt"), "x")
	writeFile(t, filepath.Join(root, "kept.log"), "x")
	writeFile(t, filepath.Join(root, "a b.md"), "x")
	run(t, root, "add", ".gitignore", "a b.md")
	run(t, root, "add", "-f", "kept.log")

	got, err := Ignored(root, []string{"build", "build/out.txt", "build/none", "kept.log", "other.log", "a b.md", "日本語.md", "docs/x.md"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"build": true, "build/out.txt": true, "build/none": true, "other.log": true, "日本語.md": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Ignored = %v, want %v (a tracked file is never ignored)", got, want)
	}

	none, err := Ignored(root, []string{"a b.md"})
	if err != nil || len(none) != 0 {
		t.Errorf("Ignored = %v, %v; want none", none, err)
	}
}

// git check-ignore refuses a path beyond a symbolic link or in a submodule,
// which a link in a document can point to
func TestIgnoredBeyondBoundary(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	run(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, ".gitignore"), "/old\nvendor/\n")
	writeFile(t, filepath.Join(root, "v2", "index.md"), "x")
	for link, dir := range map[string]string{"latest": "v2", "old": "v2"} {
		if err := os.Symlink(dir, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	// A submodule as the index records it, and an untracked repository in an
	// ignored directory
	writeFile(t, filepath.Join(root, "sub", "README.md"), "x")
	run(t, filepath.Join(root, "sub"), "init", "-q")
	run(t, root, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("a", 40)+",sub")
	// A submodule not initialized, as in a clone without --recurse-submodules
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, root, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("b", 40)+",empty")
	writeFile(t, filepath.Join(root, "vendor", "lib", "README.md"), "x")
	run(t, filepath.Join(root, "vendor", "lib"), "init", "-q")
	run(t, root, "add", ".gitignore", "latest", "v2")

	got, err := Ignored(root, []string{"latest/index.md", "old/index.md", "old", "sub/README.md", "empty/README.md", "vendor/lib/README.md", "v2/index.md"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"old/index.md": true, "old": true, "vendor/lib/README.md": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Ignored = %v, want %v", got, want)
	}
}

func TestFiles(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	run(t, root, "init", "-q")
	for name, content := range map[string]string{
		".gitignore":          "out/\n*.log\n",
		"tracked.md":          "",
		"tracked.log":         "",
		"untracked.md":        "",
		"a b/c.md":            "",
		"out/x.md":            "",
		"debug.log":           "",
		"nested/inner.md":     "",
		"sub/dir/deeper.md":   "",
		"ignored-dir/file.md": "",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(name)), content)
	}
	run(t, root, "add", "-f", "tracked.md", "tracked.log")
	run(t, filepath.Join(root, "nested"), "init", "-q")
	got, err := Files(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	// A tracked file is listed even if ignored; a nested repository is one entry
	want := []string{".gitignore", "a b/c.md", "ignored-dir/file.md", "nested/", "sub/dir/deeper.md", "tracked.log", "tracked.md", "untracked.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Files = %q, want %q", got, want)
	}
}
