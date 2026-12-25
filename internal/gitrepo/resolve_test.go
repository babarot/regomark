package gitrepo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// tree makes the files, and the symbolic links, in a new directory.
func tree(t *testing.T, files []string, links map[string]string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		p := filepath.Join(base, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range links {
		p := filepath.Join(base, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if filepath.IsAbs(target) {
			target = filepath.Join(base, target) // absolute from the base
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

func TestResolve(t *testing.T) {
	base := tree(t,
		[]string{"repo/docs/a.md", "repo/sub/b.md", "repo-other/x.md", "outside/x.md"},
		map[string]string{
			"repo/docs/in.md":        "a.md",
			"repo/docs/up.md":        "../sub/b.md",
			"repo/docs/chain.md":     "in.md",
			"repo/docs/abs.md":       "/repo/sub/b.md",
			"repo/docs/back.md":      "../../repo/sub/b.md",
			"repo/dir":               "sub",
			"repo/self":              ".",
			"repo/docs/out.md":       "../../outside/x.md",
			"repo/docs/outabs.md":    "/outside/x.md",
			"repo/docs/outgone.md":   "../../outside/gone.md",
			"repo/docs/sibling.md":   "../../repo-other/x.md",
			"repo/docs/outchain.md":  "out.md",
			"repo/ext":               "../outside",
			"repo/root":              "/",
			"repo/docs/broken.md":    "gone.md",
			"repo/docs/loop.md":      "loop.md",
			"repo/docs/under.md":     "a.md/x",
			"repo/docs/undersame.md": "a.md/../a.md",
		})
	root := filepath.Join(base, "repo")
	for p, want := range map[string]string{
		".":                ".",
		"docs/a.md":        "docs/a.md",
		"docs/in.md":       "docs/a.md",
		"docs/up.md":       "sub/b.md",
		"docs/chain.md":    "docs/a.md",
		"docs/abs.md":      "sub/b.md",
		"docs/back.md":     "sub/b.md",
		"dir":              "sub",
		"dir/b.md":         "sub/b.md",
		"self":             ".",
		"self/docs/in.md":  "docs/a.md",
		"root/repo/sub":    "sub",
		"self/self/dir/..": ".",
	} {
		if got, err := Resolve(root, p); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", p, got, err, want)
		}
	}
	for _, p := range []string{
		"docs/out.md", "docs/outabs.md", "docs/outgone.md", "docs/sibling.md", "docs/outchain.md",
		"ext", "ext/x.md", "ext/gone.md", "root", "root/outside/x.md", "root/gone",
	} {
		if got, err := Resolve(root, p); !errors.Is(err, ErrOutside) {
			t.Errorf("Resolve(%q) = %q, %v; want ErrOutside", p, got, err)
		}
	}
	for _, p := range []string{"docs/broken.md", "docs/gone.md", "docs/loop.md", "docs/under.md", "docs/undersame.md"} {
		got, err := Resolve(root, p)
		if err == nil || errors.Is(err, ErrOutside) {
			t.Errorf("Resolve(%q) = %q, %v; want a file system error", p, got, err)
		}
	}
	if _, err := Resolve(root, "docs/broken.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("broken link: %v, want ErrNotExist", err)
	}
	// Some systems allow a link to nothing at all
	if err := os.Symlink("", filepath.Join(root, "empty")); err == nil {
		if got, err := Resolve(root, "empty"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Resolve(empty) = %q, %v; want ErrNotExist", got, err)
		}
	}
	// The root itself may be named through a symbolic link
	link := filepath.Join(base, "link")
	if err := os.Symlink("repo", link); err != nil {
		t.Fatal(err)
	}
	if got, err := Resolve(link, "docs/abs.md"); err != nil || got != "sub/b.md" {
		t.Errorf("through a link to the root: %q, %v", got, err)
	}
}

func TestInGitDir(t *testing.T) {
	root := tree(t, []string{".git/HEAD", ".github/x.md", "nested/.git/HEAD", "nested/a.md", "sub/.git", "sub/a.md", "a.md"}, nil)
	for p, want := range map[string]bool{
		".":                false,
		"a.md":             false,
		".github/x.md":     false,
		"nested/a.md":      false,
		"sub/a.md":         false,
		".git":             true,
		".git/HEAD":        true,
		"nested/.git/HEAD": true,
		"sub/.git":         true, // the file that says where the git directory is
	} {
		if got := InGitDir(root, p); got != want {
			t.Errorf("InGitDir(%q) = %v, want %v", p, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, ".GIT")); err == nil && !InGitDir(root, ".GIT/HEAD") {
		t.Error("InGitDir(.GIT/HEAD) = false on a case-insensitive file system")
	}
}
