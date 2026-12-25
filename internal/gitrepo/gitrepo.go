// Package gitrepo asks git about the repository regomark runs in.
package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// git runs git in dir and returns what it prints. The repository may not be
// the user's own, and its configuration can name commands for git to run, so
// what would run one is turned off:
//   - core.fsmonitor, which git runs when it reads the index. The value is
//     empty since git before 2.36 takes "false" for the name of a command.
//   - In a partial clone, fetching an object that is missing, such as a
//     .gitignore outside a sparse checkout. Git knows the variable since 2.45,
//     and the maintenance releases of 2.39 to 2.44 since 2.39.4, 2.40.2,
//     2.41.1, 2.42.2, 2.43.4 and 2.44.1.
func git(dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.fsmonitor="}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_NO_LAZY_FETCH=1")
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Root returns the top-level directory of the worktree that contains dir.
func Root(dir string) (string, error) {
	out, err := git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil
}

// Ignored returns which of the root-relative paths git ignores. Tracked
// paths are never ignored, as in git check-ignore. A path that goes through a
// symbolic link or into a nested repository, such as a submodule, is ignored
// when that link or repository is: git check-ignore refuses such a path. No
// file has a NUL in its name, so a path with one is not ignored.
func Ignored(root string, paths []string) (map[string]bool, error) {
	ignored := map[string]bool{}
	if len(paths) == 0 {
		return ignored, nil
	}
	b := boundaries{root: root, seen: map[string]bool{}}
	asked := make(map[string]string, len(paths))
	var queries []string
	for _, p := range paths {
		q := b.of(p)
		if strings.ContainsRune(q, 0) {
			continue // it would be two paths to git
		}
		q = "./" + q // so that git does not read a ":" as pathspec magic
		asked[p] = q
		queries = append(queries, q)
	}
	if b.err != nil {
		return nil, b.err
	}
	if len(queries) == 0 {
		return ignored, nil
	}
	out, err := git(root, strings.NewReader(strings.Join(queries, "\x00")+"\x00"), "check-ignore", "--stdin", "-z")
	if err != nil {
		// Exit status 1 means none of the paths is ignored
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return ignored, nil
		}
		return nil, err
	}
	hits := map[string]bool{}
	for q := range strings.SplitSeq(string(out), "\x00") {
		if q != "" {
			hits[q] = true
		}
	}
	for p, q := range asked {
		if hits[q] {
			ignored[p] = true
		}
	}
	return ignored, nil
}

// boundaries finds where a path leaves what git check-ignore can look at.
type boundaries struct {
	root     string
	seen     map[string]bool // whether a root-relative directory is a boundary
	gitlinks map[string]bool // the submodules the index records, initialized or not
	err      error
}

// of returns the first directory on the way to the root-relative path p that
// is a symbolic link or a nested repository, or p itself when there is none.
func (b *boundaries) of(p string) string {
	for i := range len(p) {
		if p[i] != '/' {
			continue
		}
		dir := p[:i]
		is, ok := b.seen[dir]
		if !ok {
			is = b.boundary(dir)
			b.seen[dir] = is
		}
		if is {
			return dir
		}
	}
	return p
}

func (b *boundaries) boundary(dir string) bool {
	if b.gitlinks == nil && b.err == nil {
		b.gitlinks, b.err = gitlinks(b.root)
	}
	if b.gitlinks[dir] {
		return true
	}
	full := filepath.Join(b.root, filepath.FromSlash(dir))
	info, err := os.Lstat(full)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	_, err = os.Lstat(filepath.Join(full, ".git"))
	return info.IsDir() && err == nil
}

// gitlinks returns the root-relative paths of the submodules in the index. A
// submodule not initialized has no .git in the worktree.
func gitlinks(root string) (map[string]bool, error) {
	out, err := git(root, nil, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	links := map[string]bool{}
	for e := range strings.SplitSeq(string(out), "\x00") {
		// <mode> <object> <stage>\t<path>
		if meta, p, ok := strings.Cut(e, "\t"); ok && strings.HasPrefix(meta, "160000 ") {
			links[p] = true
		}
	}
	return links, nil
}

// Files returns the root-relative paths of the files in the worktree that git
// does not ignore: the tracked ones and the untracked ones not ignored, as git
// ls-files lists them. It does not look inside .git, nor inside a nested
// repository such as a submodule, which it lists as one entry. A tracked
// file may be missing from the worktree.
func Files(root string) ([]string, error) {
	out, err := git(root, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []string
	for p := range strings.SplitSeq(string(out), "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	return files, nil
}
