package input

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/babarot/regomark/internal/config"
	"github.com/babarot/regomark/internal/gitrepo"
	"github.com/babarot/regomark/internal/glob"
)

// Build reads the documents the configuration names from the repository at
// root and resolves their links.
func Build(root string, cfg *config.Config) (*Input, error) {
	sources, err := documentSources(root, cfg)
	if err != nil {
		return nil, err
	}
	files, err := files(root, cfg.Files)
	if err != nil {
		return nil, err
	}
	in := &Input{SchemaVersion: SchemaVersion, Root: ".", Documents: []Document{}, Files: files, Judgments: []Judgment{}, Sources: map[string][]byte{}}
	for _, s := range sources {
		p := s.path
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(s.real)))
		if err != nil {
			return nil, err
		}
		blocks, links, meta, err := Parse(src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		in.Documents = append(in.Documents, Document{Path: p, Name: path.Base(p), Meta: meta, Blocks: blocks, Links: links})
		in.Sources[p] = src
	}
	if err := resolveLinks(root, in.Documents); err != nil {
		return nil, err
	}
	return in, nil
}

// source is where a document is read from.
type source struct {
	path string // root-relative, as the configuration names it
	real string // the same with every symbolic link resolved
}

// documentSources returns the documents the configuration names, sorted by
// path, leaving out the excluded ones and the ones git ignores. The
// repository may not be the user's own, so a document that resolves to
// something other than its files is an error: the policies would see it, and
// could print it.
func documentSources(root string, cfg *config.Config) ([]source, error) {
	var (
		paths []string
		err   error
	)
	if cfg.Documents.Patterns == nil {
		paths, err = dirPaths(root, cfg.Documents.Dir)
	} else {
		paths, err = matchingPaths(root, cfg.Documents.Patterns)
	}
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, cfg.Excluded)
	ignored, err := gitrepo.Ignored(root, paths)
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, func(p string) bool { return ignored[p] })
	// A document that cannot be read stops the check rather than dropping
	// out of it, which would let the rest pass
	slices.Sort(paths)
	var (
		sources []source
		linked  []string // what the paths with a symbolic link resolve to
	)
	for _, p := range paths {
		real, err := resolveDocuments(root, p)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(real)))
		if err != nil {
			return nil, fmt.Errorf("documents: cannot read %s: %w", p, gitrepo.UnwrapPath(err))
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("documents: %s is not a regular file", p)
		}
		sources = append(sources, source{path: p, real: real})
		if real != p {
			linked = append(linked, real)
		}
	}
	ignored, err = gitrepo.IgnoredResolved(root, linked)
	if err != nil {
		return nil, err
	}
	for _, s := range sources {
		if ignored[s.real] {
			return nil, fmt.Errorf("documents: %s resolves to a file git ignores", s.path)
		}
	}
	if len(paths) == 0 {
		if cfg.Documents.Patterns == nil {
			return nil, fmt.Errorf("documents: no Markdown documents to check in %s", cfg.Documents)
		}
		return nil, fmt.Errorf("documents: no Markdown documents match %s%s", cfg.Documents, directoryHint(root, cfg.Documents.Patterns))
	}
	return sources, nil
}

// directoryHint says how to name the documents of a directory when one of the
// patterns, which match files, is a directory of the repository. It is empty
// when none is.
func directoryHint(root string, patterns []string) string {
	for _, p := range patterns {
		if glob.HasMeta(p) {
			continue
		}
		real, err := gitrepo.Resolve(root, p)
		if err != nil {
			continue
		}
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(real))); err == nil && info.IsDir() {
			return fmt.Sprintf("; %s is a directory: write %s for the documents right in it, or %s for those below it too", p, path.Join(p, "*.md"), path.Join(p, "**/*.md"))
		}
	}
	return ""
}

// resolveDocuments resolves the symbolic links in p, a document or the
// directory of the documents, which must stay in the repository and out of
// .git.
func resolveDocuments(root, p string) (string, error) {
	real, err := gitrepo.Resolve(root, p)
	switch {
	case errors.Is(err, gitrepo.ErrOutside):
		return "", fmt.Errorf("documents: %s resolves to a path outside the repository", p)
	case err != nil:
		return "", fmt.Errorf("documents: cannot read %s: %w", p, gitrepo.UnwrapPath(err))
	case gitrepo.InGitDir(root, real):
		return "", fmt.Errorf("documents: %s resolves to a path in .git", p)
	}
	return real, nil
}

// dirPaths returns the root-relative paths of the Markdown files right in
// the directory dir.
func dirPaths(root, dir string) ([]string, error) {
	// Before listing it, or an error could name a file that is outside
	real, err := resolveDocuments(root, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("documents: %s does not exist", dir)
		}
		return nil, err
	}
	abs := filepath.Join(root, filepath.FromSlash(real))
	if info, err := os.Lstat(abs); err == nil && !info.IsDir() {
		return nil, fmt.Errorf("documents: %s is a file, not a directory; to name files, write a list of patterns, such as [%s]", dir, dir)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("documents: cannot read %s: %w", dir, gitrepo.UnwrapPath(err))
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && isMarkdown(e.Name()) {
			paths = append(paths, path.Join(dir, e.Name()))
		}
	}
	return paths, nil
}

// matchingPaths returns the root-relative paths of the Markdown files in the
// worktree that match one of the patterns. It lists what git lists, so it
// does not go into what git ignores, .git or a nested repository such as a
// submodule.
func matchingPaths(root string, patterns []string) ([]string, error) {
	files, err := gitrepo.Files(root)
	if err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}
	var paths []string
	for _, f := range files {
		if !isMarkdown(path.Base(f)) || !slices.ContainsFunc(patterns, func(pat string) bool { return glob.Match(pat, f) }) {
			continue
		}
		// Tracked but deleted, or outside a sparse checkout: not in the
		// worktree, so not a document
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f))); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		paths = append(paths, f)
	}
	// An unmerged file is listed once per stage
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

// files returns the files that match one of the patterns, of any kind, sorted
// by path: what git lists (so nothing it ignores) and the worktree has, as
// for the documents. A directory, such as a submodule that git lists as one entry, is
// not a file. With no patterns, it returns none; with patterns that match
// nothing, an error, so that a misspelled pattern does not leave the rules
// that read the files silently passing.
func files(root string, patterns config.Files) ([]File, error) {
	files := []File{}
	if patterns == nil {
		return files, nil
	}
	listed, err := gitrepo.Files(root)
	if err != nil {
		return nil, fmt.Errorf("files: %w", err)
	}
	var paths []string
	for _, f := range listed {
		if !slices.ContainsFunc(patterns, func(pat string) bool { return glob.Match(pat, f) }) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f)))
		if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("files: %s: %w", f, gitrepo.UnwrapPath(err))
		}
		paths = append(paths, f)
	}
	slices.Sort(paths)
	// An unmerged file is listed once per stage
	paths = slices.Compact(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("files: no files match %s", patterns)
	}
	for _, p := range paths {
		files = append(files, File{Path: p, Name: path.Base(p), Dir: path.Dir(p)})
	}
	return files, nil
}

func isMarkdown(name string) bool {
	return strings.HasSuffix(name, ".md")
}

// resolveLinks sets the target and the kind of every link.
func resolveLinks(root string, docs []Document) error {
	var local []string
	for i := range docs {
		for j := range docs[i].Links {
			l := &docs[i].Links[j]
			target, external := resolve(docs[i].Path, l.Dest)
			l.Target = target
			switch {
			case external:
				l.Kind = KindExternal
			case outside(target):
				l.Kind = KindOutside
			default:
				if target != "." {
					local = append(local, target)
				}
			}
		}
	}
	slices.Sort(local)
	local = slices.Compact(local)
	ignored, err := gitrepo.Ignored(root, local)
	if err != nil {
		return err
	}
	w := newWorktree(root)
	for i := range docs {
		for j := range docs[i].Links {
			l := &docs[i].Links[j]
			if l.Kind != "" {
				continue
			}
			switch {
			case ignored[l.Target]:
				// Not in a fresh clone, so missing here too: the result is the
				// same in a working copy and in CI
				l.Kind = KindMissing
			default:
				l.Kind = w.kind(l.Target)
			}
		}
	}
	return nil
}

// worktree looks up paths in the worktree with their case as written, so that
// a case-insensitive file system finds no more than a case-sensitive one. It
// does not look outside the repository, where a symbolic link may lead.
type worktree struct {
	root string
	dirs map[string]listing
}

// listing is what a directory has in it.
type listing struct {
	names   []string
	outside bool // it is out of the repository, and not listed
}

func newWorktree(root string) worktree {
	return worktree{root: root, dirs: map[string]listing{}}
}

func (w *worktree) kind(target string) string {
	if target == "." {
		return KindDir
	}
	dir := "."
	for name := range strings.SplitSeq(target, "/") {
		l, ok := w.dirs[dir]
		if !ok {
			l = w.list(dir)
			w.dirs[dir] = l
		}
		if l.outside {
			return KindOutside
		}
		if !slices.Contains(l.names, name) {
			return KindMissing
		}
		dir = path.Join(dir, name)
	}
	real, err := gitrepo.Resolve(w.root, target)
	if errors.Is(err, gitrepo.ErrOutside) {
		return KindOutside
	}
	if err != nil {
		return KindMissing // a broken symbolic link
	}
	info, err := os.Lstat(filepath.Join(w.root, filepath.FromSlash(real)))
	switch {
	case err != nil:
		return KindMissing
	case info.IsDir():
		return KindDir
	default:
		return KindFile
	}
}

// list lists the root-relative directory dir. One that is not a directory, or
// cannot be read, has nothing in it.
func (w *worktree) list(dir string) listing {
	real, err := gitrepo.Resolve(w.root, dir)
	if err != nil {
		return listing{outside: errors.Is(err, gitrepo.ErrOutside)}
	}
	entries, err := os.ReadDir(filepath.Join(w.root, filepath.FromSlash(real)))
	if err != nil {
		return listing{}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return listing{names: names}
}
