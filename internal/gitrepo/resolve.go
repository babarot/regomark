package gitrepo

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// ErrOutside is the error of Resolve for a path that leads out of the
// repository.
var ErrOutside = errors.New("outside the repository")

// maxLinks is how many symbolic links Resolve follows for one path.
const maxLinks = 255

// Resolve follows every symbolic link in the root-relative path p and returns
// the root-relative path of what it leads to, which has no links in it. It is
// ErrOutside when that is out of the repository, whether it exists there or
// not: Resolve does not look at anything outside, so the result neither tells
// what is there nor changes from one machine to another. A link may leave the
// repository and come back, as an absolute one into it does, but not by way
// of a link outside.
func Resolve(root, p string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	at, rest := ".", p // resolved so far, and still to resolve from there
	// leave goes on from a path outside root, or at least not known to be in it
	leave := func(full string) error {
		rel, err := filepath.Rel(root, full)
		if err != nil || !filepath.IsLocal(rel) {
			return ErrOutside
		}
		at, rest = ".", filepath.ToSlash(rel)
		return nil
	}
	links := 0
	for rest != "" {
		name, after, _ := strings.Cut(rest, "/")
		rest = after
		switch name {
		case "", ".":
			continue
		case "..":
			if at == "." {
				if err := leave(filepath.Join(filepath.Dir(root), filepath.FromSlash(rest))); err != nil {
					return "", err
				}
				continue
			}
			at = path.Dir(at)
			continue
		}
		next := path.Join(at, name)
		full := filepath.Join(root, filepath.FromSlash(next))
		info, err := os.Lstat(full)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			if rest != "" && !info.IsDir() {
				return "", syscall.ENOTDIR
			}
			at = next
			continue
		}
		if links++; links > maxLinks {
			return "", errors.New("too many symbolic links")
		}
		target, err := os.Readlink(full)
		if err != nil {
			return "", err
		}
		if target == "" { // macOS allows such a link
			return "", syscall.ENOENT
		}
		// On Windows, a path from the root of a drive is not absolute
		if filepath.IsAbs(target) || filepath.VolumeName(target) != "" || os.IsPathSeparator(target[0]) {
			if err := leave(filepath.Join(target, filepath.FromSlash(rest))); err != nil {
				return "", err
			}
			continue
		}
		target = filepath.ToSlash(target)
		if rest != "" {
			target += "/" + rest
		}
		rest = target
	}
	return at, nil
}

// IgnoredResolved is Ignored for paths as Resolve returns them. A symbolic
// link may spell a name otherwise than the directory does, in another case or
// Unicode normalization, on a file system that takes both for the same, and
// git would not match the spelling of the link against .gitignore.
func IgnoredResolved(root string, paths []string) (map[string]bool, error) {
	spellings := make(map[string][]string, len(paths))
	var queries []string
	for _, p := range paths {
		disk := onDisk(root, p)
		// git on macOS composes the names it reads from a directory
		// (core.precomposeUnicode), but not the ones it is asked about
		spellings[p] = []string{disk, norm.NFC.String(disk)}
		queries = append(queries, spellings[p]...)
	}
	hits, err := Ignored(root, queries)
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for p, qs := range spellings {
		for _, q := range qs {
			if hits[q] {
				ignored[p] = true
			}
		}
	}
	return ignored, nil
}

// onDisk returns the root-relative path p, which has no symbolic links in it,
// with every name spelled as its directory lists it.
func onDisk(root, p string) string {
	at := "."
	for name := range strings.SplitSeq(p, "/") {
		at = path.Join(at, listedName(filepath.Join(root, filepath.FromSlash(at)), name))
	}
	return at
}

// listedName returns the name dir lists for the file that name finds in it,
// or name itself when there is none.
func listedName(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}
	for _, e := range entries {
		if e.Name() == name {
			return name
		}
	}
	info, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name
	}
	for _, e := range entries {
		if i, err := e.Info(); err == nil && os.SameFile(i, info) {
			return e.Name()
		}
	}
	return name
}

// InGitDir reports whether the root-relative path p, as Resolve returns it,
// is .git or in it, that of a nested repository included. It compares files
// rather than names, since .GIT is .git on a case-insensitive file system.
func InGitDir(root, p string) bool {
	dir := root
	for name := range strings.SplitSeq(p, "/") {
		child := filepath.Join(dir, name)
		git, err := os.Stat(filepath.Join(dir, ".git"))
		if err == nil {
			if info, err := os.Stat(child); err == nil && os.SameFile(git, info) {
				return true
			}
		}
		dir = child
	}
	return false
}

// UnwrapPath drops the path, often an absolute one, from a file system error,
// for a message that names the file already as the user knows it.
func UnwrapPath(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	return err
}
