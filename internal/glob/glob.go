// Package glob matches root-relative, slash-separated paths against
// patterns: path.Match patterns in which a segment that is exactly ** matches
// any number of directories, none included.
package glob

import (
	"path"
	"strings"
)

// HasMeta reports whether s has any of the characters that make it a
// pattern rather than a path.
func HasMeta(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

// Validate reports whether pattern is malformed, returning
// path.ErrBadPattern if it is.
func Validate(pattern string) error {
	if !recursive(pattern) {
		_, err := path.Match(pattern, "")
		return err
	}
	for seg := range strings.SplitSeq(pattern, "/") {
		if _, err := path.Match(seg, ""); err != nil {
			return err
		}
	}
	return nil
}

// Match reports whether name matches pattern. A malformed pattern matches
// nothing. A pattern without a ** segment matches exactly as path.Match does.
func Match(pattern, name string) bool {
	if !recursive(pattern) {
		ok, _ := path.Match(pattern, name)
		return ok
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

// recursive reports whether pattern has a ** segment.
func recursive(pattern string) bool {
	for seg := range strings.SplitSeq(pattern, "/") {
		if seg == "**" {
			return true
		}
	}
	return false
}

// matchSegments goes back only to the last ** it passed: the segments between
// two ** are best matched as far left as they go, which leaves the most of
// name to the rest of pat. So it takes at most len(pat) * len(name) steps or
// so, however many ** there are.
func matchSegments(pat, name []string) bool {
	p, n := 0, 0
	// the last ** passed, and where in name the segments after it are tried
	star, from := -1, 0
	for n < len(name) {
		if p < len(pat) {
			if pat[p] == "**" {
				star, from = p, n
				p++
				continue
			}
			if ok, _ := path.Match(pat[p], name[n]); ok {
				p++
				n++
				continue
			}
		}
		if star < 0 {
			return false
		}
		from++
		p, n = star+1, from
	}
	for p < len(pat) && pat[p] == "**" {
		p++
	}
	return p == len(pat)
}
