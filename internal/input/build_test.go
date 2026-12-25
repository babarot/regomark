package input

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/babarot/regomark/internal/config"
)

func TestWorktreeKind(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(root, "docs", "broken")); err != nil {
		t.Fatal(err)
	}
	// Out of the repository, there or not
	for name, target := range map[string]string{"ext": t.TempDir(), "gone": filepath.Join(t.TempDir(), "gone"), "in": "docs"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	w := newWorktree(root)
	for target, want := range map[string]string{
		".":            KindDir,
		"docs":         KindDir,
		"docs/sub":     KindDir,
		"docs/a.md":    KindFile,
		"docs/A.md":    KindMissing, // even on a case-insensitive file system
		"Docs/a.md":    KindMissing,
		"docs/b.md":    KindMissing,
		"docs/a.md/x":  KindMissing,
		"docs/broken":  KindMissing,
		"missing/a.md": KindMissing,
		"in":           KindDir,
		"in/a.md":      KindFile,
		"in/A.md":      KindMissing,
		"ext":          KindOutside,
		"ext/x.md":     KindOutside,
		"gone":         KindOutside,
		"gone/x.md":    KindOutside,
	} {
		if got := w.kind(target); got != want {
			t.Errorf("kind(%q) = %s, want %s", target, got, want)
		}
	}
}

func TestBuild(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	root := t.TempDir()
	files := map[string]string{
		".gitignore":       "docs/local*.md\nout/\n",
		"docs/b.md":        "# B\n\n[a](a.md) [out](../out/x.txt) [ext](https://example.com)\n",
		"docs/a.md":        "# A\n",
		"docs/local.md":    "# ignored document\n",
		"docs/000-tmpl.md": "# excluded document\n",
		"docs/notes.txt":   "not Markdown\n",
		"docs/sub/c.md":    "# not right in the directory\n",
		"out/x.txt":        "x\n",
	}
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A symbolic link to a document is a document
	if err := os.Symlink("a.md", filepath.Join(root, "docs", "c.md")); err != nil {
		t.Fatal(err)
	}
	// One to nothing cannot be read; ignored or excluded, it is not checked
	for _, name := range []string{"local-broken.md", "000-broken.md"} {
		if err := os.Symlink("nowhere.md", filepath.Join(root, "docs", name)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	in, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs"}, Exclude: []string{"docs/000-*.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(in); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, d := range in.Documents {
		paths = append(paths, d.Path)
	}
	if want := []string{"docs/a.md", "docs/b.md", "docs/c.md"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("documents = %v, want %v", paths, want)
	}
	links := in.Documents[1].Links
	want := []Link{
		{Dest: "a.md", Text: "a", Line: 3, Target: "docs/a.md", Kind: KindFile},
		{Dest: "../out/x.txt", Text: "out", Line: 3, Target: "out/x.txt", Kind: KindMissing},
		{Dest: "https://example.com", Text: "ext", Line: 3, Target: "", Kind: KindExternal},
	}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("links:\n got %+v\nwant %+v", links, want)
	}

	if err := os.Symlink("nowhere.md", filepath.Join(root, "docs", "e.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs"}, Exclude: []string{"docs/000-*.md"}}); err == nil || !strings.Contains(err.Error(), "cannot read docs/e.md") {
		t.Errorf("Build with a broken link as a document: error = %v", err)
	}
	if _, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs/sub/none"}}); err == nil {
		t.Error("Build succeeded on a missing directory")
	}
	if _, err := Build(root, &config.Config{Documents: config.Documents{Dir: "out"}}); err == nil {
		t.Error("Build succeeded without documents")
	}
}

func TestBuildPatterns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	root := t.TempDir()
	for name, content := range map[string]string{
		".gitignore":               "local/\n",
		"AGENTS.md":                "# root\n",
		"CLAUDE.md":                "# root\n",
		"README.md":                "# not named\n",
		"a/AGENTS.md":              "# a\n",
		"a/b/c/AGENTS.md":          "# c\n",
		"a/b/c/AGENTS.txt":         "not Markdown\n",
		"docs/x.md":                "# x\n",
		"docs/deep/er/y.md":        "# y\n",
		"docs/drafts/z.md":         "# excluded\n",
		"docs/AGENTS.md":           "# matched twice\n",
		"local/AGENTS.md":          "# ignored\n",
		"nested/AGENTS.md":         "# in a nested repository\n",
		".git-not/AGENTS.md":       "# not .git\n",
		"docs.md/not-a-doc.txt":    "x\n",
		"other/docs/x.md":          "# docs not at the root\n",
		"other/AGENTS.md.d/x.conf": "x\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	// One in a nested repository is not one of this repository's
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("git", "init", "-q", "nested")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init nested: %v\n%s", err, out)
	}
	// One tracked but deleted from the worktree is not one either
	cmd = exec.Command("git", "add", "a/AGENTS.md", "docs/gone.md")
	if err := os.WriteFile(filepath.Join(root, "docs", "gone.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(root, "docs", "gone.md")); err != nil {
		t.Fatal(err)
	}
	// Nor is one in .git
	if err := os.WriteFile(filepath.Join(root, ".git", "AGENTS.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	paths := func(cfg *config.Config) ([]string, error) {
		t.Helper()
		in, err := Build(root, cfg)
		if err != nil {
			return nil, err
		}
		if err := Validate(in); err != nil {
			t.Fatal(err)
		}
		var ps []string
		for _, d := range in.Documents {
			if d.Name != path.Base(d.Path) {
				t.Errorf("name %q of %q", d.Name, d.Path)
			}
			ps = append(ps, d.Path)
		}
		return ps, nil
	}

	got, err := paths(&config.Config{
		Documents: config.Documents{Patterns: []string{"**/AGENTS.md", "**/CLAUDE.md", "docs/**/*.md"}},
		Exclude:   []string{"**/drafts/**"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		".git-not/AGENTS.md",
		"AGENTS.md",
		"CLAUDE.md",
		"a/AGENTS.md",
		"a/b/c/AGENTS.md",
		"docs/AGENTS.md",
		"docs/deep/er/y.md",
		"docs/x.md",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("documents = %v, want %v", got, want)
	}

	// A pattern that names something other than Markdown matches nothing
	_, err = paths(&config.Config{Documents: config.Documents{Patterns: []string{"**/*.txt", "**/AGENTS.md.d"}}})
	if err == nil || !strings.Contains(err.Error(), "documents: no Markdown documents match **/*.txt, **/AGENTS.md.d") {
		t.Errorf("no match: error = %v", err)
	}
	// Ignored and excluded documents leave nothing
	_, err = paths(&config.Config{Documents: config.Documents{Patterns: []string{"local/*.md", "docs/drafts/*"}}, Exclude: []string{"docs/**"}})
	if err == nil || !strings.Contains(err.Error(), "no Markdown documents match") {
		t.Errorf("all left out: error = %v", err)
	}

	// An ignored directory that cannot be read is not looked into
	if err := os.MkdirAll(filepath.Join(root, "local", "locked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "local", "locked"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "local", "locked"), 0o755) })
	if _, err := paths(&config.Config{Documents: config.Documents{Patterns: []string{"**/AGENTS.md"}}}); err != nil {
		t.Errorf("with an unreadable ignored directory: %v", err)
	}

	// A broken symbolic link that matches cannot be read
	if err := os.Symlink("nowhere.md", filepath.Join(root, "a", "b", "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	_, err = paths(&config.Config{Documents: config.Documents{Patterns: []string{"**/CLAUDE.md"}}})
	if err == nil || !strings.Contains(err.Error(), "cannot read a/b/CLAUDE.md") {
		t.Errorf("broken link: error = %v", err)
	}
}

func TestBuildFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	root := t.TempDir()
	for name, content := range map[string]string{
		".gitignore":              "local/\n",
		"docs/a.md":               "# a\n",
		"action.yml":              "root\n",
		"build/action.yml":        "build\n",
		"deploy/action.yaml":      "deploy\n",
		"deploy/README.md":        "# deploy\n",
		"setup/nested/action.yml": "nested\n",
		"local/action.yml":        "ignored\n",
		"nested/action.yml":       "in a nested repository\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("init", "-q", "nested")
	// Tracked but deleted from the worktree: not a file
	if err := os.MkdirAll(filepath.Join(root, "gone"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "gone", "action.yml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "gone/action.yml")
	if err := os.RemoveAll(filepath.Join(root, "gone")); err != nil {
		t.Fatal(err)
	}

	cfg := func(files config.Files) *config.Config {
		return &config.Config{Documents: config.Documents{Dir: "docs"}, Files: files}
	}
	in, err := Build(root, cfg(config.Files{"*/action.yml", "*/action.yaml", "action.yml", "*", "nested", "nested/"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(in); err != nil {
		t.Fatal(err)
	}
	want := []File{
		{Path: ".gitignore", Name: ".gitignore", Dir: "."},
		{Path: "action.yml", Name: "action.yml", Dir: "."},
		{Path: "build/action.yml", Name: "action.yml", Dir: "build"},
		{Path: "deploy/action.yaml", Name: "action.yaml", Dir: "deploy"},
	}
	if !reflect.DeepEqual(in.Files, want) {
		t.Errorf("files = %#v, want %#v", in.Files, want)
	}

	if in, err := Build(root, cfg(nil)); err != nil || in.Files == nil || len(in.Files) != 0 {
		t.Errorf("without files: %#v, %v; want none", in.Files, err)
	}
	if _, err := Build(root, cfg(config.Files{"*/action.json", "local/*"})); err == nil || !strings.Contains(err.Error(), "files: no files match */action.json, local/*") {
		t.Errorf("error = %v, want no files match", err)
	}
}

// TestBuildSymlinks checks that a document is read only when what it
// resolves to is a file of the repository that git does not ignore.
func TestBuildSymlinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	// setup makes a repository in repo/ with the symbolic links, beside
	// outside/
	setup := func(t *testing.T, links map[string]string) string {
		t.Helper()
		base := t.TempDir()
		root := filepath.Join(base, "repo")
		for name, content := range map[string]string{
			"outside/secret.md":  "# secret\n",
			"repo/.gitignore":    ".env\nprivate/\n",
			"repo/.env":          "TOKEN=x\n",
			"repo/private/p.md":  "# private\n",
			"repo/AGENTS.md":     "# agents\n",
			"repo/docs/a.md":     "# a\n",
			"repo/notes/deep.md": "# deep\n",
		} {
			p := filepath.Join(base, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("git", "init", "-q")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
		if err := os.WriteFile(filepath.Join(root, ".git", "x.md"), []byte("# git\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for name, target := range links {
			if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(name))); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}

	const (
		outside = " resolves to a path outside the repository"
		inGit   = " resolves to a path in .git"
		ignored = " resolves to a file git ignores"
	)
	for name, tt := range map[string]struct {
		links   map[string]string
		dir     string // default: docs
		exclude []string
		want    string // the error, or none
	}{
		"outside":                {links: map[string]string{"docs/l.md": "../../outside/secret.md"}, want: "docs/l.md" + outside},
		"outside, not there":     {links: map[string]string{"docs/l.md": "../../outside/gone.md"}, want: "docs/l.md" + outside},
		"outside, a device":      {links: map[string]string{"docs/l.md": os.DevNull}, want: "docs/l.md" + outside},
		"outside, excluded":      {links: map[string]string{"docs/l.md": "../../outside/secret.md"}, exclude: []string{"docs/l.md"}},
		"in .git":                {links: map[string]string{"docs/l.md": "../.git/HEAD"}, want: "docs/l.md" + inGit},
		"ignored":                {links: map[string]string{"docs/l.md": "../.env"}, want: "docs/l.md" + ignored},
		"in an ignored dir":      {links: map[string]string{"docs/l.md": "../private/p.md"}, want: "docs/l.md" + ignored},
		"through a link":         {links: map[string]string{"docs/l.md": "m", "docs/m": "../.env"}, want: "docs/l.md" + ignored},
		"inside":                 {links: map[string]string{"docs/l.md": "../AGENTS.md"}},
		"directory outside":      {links: map[string]string{"ext": "../outside"}, dir: "ext", want: "ext" + outside},
		"directory in .git":      {links: map[string]string{"ext": ".git"}, dir: "ext", want: "ext" + inGit},
		".git itself":            {dir: ".git", want: ".git" + inGit},
		"directory git ignores":  {links: map[string]string{"ext": "private"}, dir: "ext", want: "ext/p.md" + ignored},
		"directory inside":       {links: map[string]string{"ext": "notes"}, dir: "ext"},
		"directory through link": {links: map[string]string{"up": ".."}, dir: "up/outside", want: "up/outside" + outside},
	} {
		t.Run(name, func(t *testing.T) {
			root := setup(t, tt.links)
			dir := tt.dir
			if dir == "" {
				dir = "docs"
			}
			docs := []config.Documents{{Dir: dir}}
			if tt.dir == "" {
				docs = append(docs, config.Documents{Patterns: []string{"docs/**"}})
			}
			for _, d := range docs {
				in, err := Build(root, &config.Config{Documents: d, Exclude: tt.exclude})
				if tt.want == "" {
					if err != nil {
						t.Errorf("%s: %v", d, err)
					}
					continue
				}
				if err == nil || err.Error() != "documents: "+tt.want {
					t.Errorf("%s: error = %v, want %q; input: %+v", d, err, tt.want, in)
				}
			}
		})
	}

	// The name in the link need not be the one .gitignore or the directory has,
	// where the file system takes them for the same
	for name, tt := range map[string]struct{ rule, file, link string }{
		"other case":               {"creds.txt", "creds.txt", "CREDS.TXT"},
		"decomposed in the link":   {"priv\u00e9.txt", "priv\u00e9.txt", "prive\u0301.txt"},
		"decomposed in the file":   {"priv\u00e9.txt", "prive\u0301.txt", "priv\u00e9.txt"},
		"decomposed in both":       {"priv\u00e9.txt", "prive\u0301.txt", "prive\u0301.txt"},
		"other case, in directory": {"S/", "S/x.txt", "s/X.TXT"},
	} {
		t.Run(name, func(t *testing.T) {
			root := setup(t, map[string]string{"docs/l.md": "../" + tt.link})
			p := filepath.Join(root, filepath.FromSlash(tt.file))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			for p, content := range map[string]string{p: "SECRET=1\n", filepath.Join(root, ".gitignore"): tt.rule + "\n"} {
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(tt.link))); err != nil {
				t.Skip("the file system tells the names apart")
			}
			// As in a repository made on a case-sensitive file system
			cmd := exec.Command("git", "config", "core.ignorecase", "false")
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git config: %v\n%s", err, out)
			}
			_, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs"}})
			if err == nil || err.Error() != "documents: docs/l.md"+ignored {
				t.Errorf("error = %v", err)
			}
		})
	}

	t.Run("path and content", func(t *testing.T) {
		root := setup(t, map[string]string{"docs/l.md": "../AGENTS.md"})
		in, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(in.Sources["docs/l.md"]); got != "# agents\n" {
			t.Errorf("source of docs/l.md = %q", got)
		}
	})
}

// TestBuildPathspecLinks checks that a link git would read as pathspec magic,
// or with a NUL in it, is told like any other and does not stop the check.
func TestBuildPathspecLinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "[a](a.md) [b](%00) [c](/:!a.md) [d](/%3A%28exclude%29a.md) [e](/docs/%00) [f](a.md%00b)\n"
	if err := os.WriteFile(filepath.Join(root, "docs", "a.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"a.md":                  KindFile,
		"%00":                   KindMissing,
		"/:!a.md":               KindMissing,
		"/%3A%28exclude%29a.md": KindMissing,
		"/docs/%00":             KindMissing,
		"a.md%00b":              KindMissing,
	}
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	kinds := func() map[string]string {
		t.Helper()
		in, err := Build(root, &config.Config{Documents: config.Documents{Dir: "docs"}})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, l := range in.Documents[0].Links {
			got[l.Dest] = l.Kind
		}
		return got
	}
	if got := kinds(); !reflect.DeepEqual(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}

	// Such a name can be that of a file, though not on Windows
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.WriteFile(filepath.Join(root, ":!a.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	want["/:!a.md"] = KindFile
	if got := kinds(); !reflect.DeepEqual(got, want) {
		t.Errorf("with the file: kinds = %v, want %v", got, want)
	}
}
