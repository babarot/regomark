package glob

import (
	"path"
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"**/AGENTS.md", "AGENTS.md", true},
		{"**/AGENTS.md", "a/AGENTS.md", true},
		{"**/AGENTS.md", "a/b/c/AGENTS.md", true},
		{"**/AGENTS.md", "a/xAGENTS.md", false},
		{"**/AGENTS.md", "AGENTS.md/x", false},
		{"docs/**/*.md", "docs/a.md", true},
		{"docs/**/*.md", "docs/x/y/a.md", true},
		{"docs/**/*.md", "docs/x/a.txt", false},
		{"docs/**/*.md", "other/a.md", false},
		{"docs/**/*.md", "a.md", false},
		{"docs/**", "docs/x/y.md", true},
		{"**", "a/b.md", true},
		{"a/**/**/b.md", "a/b.md", true},
		{"a/**/b/**/c.md", "a/x/b/y/z/c.md", true},
		{"a/**/b/**/c.md", "a/x/y/c.md", false},
		{"**/[ab].md", "x/b.md", true},
		// ** inside a segment is two *, as in path.Match
		{"docs/**.md", "docs/a.md", true},
		{"docs/**.md", "docs/x/a.md", false},
		{"docs/000-*.md", "docs/000-a.md", true},
		{"docs/000-*.md", "docs/sub/000-a.md", false},
		{"[", "[", false},
		{"**/[", "a/[", false},
	}
	for _, tt := range tests {
		if got := Match(tt.pattern, tt.name); got != tt.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}

// A pattern without a ** segment matches what path.Match matches
func TestMatchAsPathMatch(t *testing.T) {
	names := []string{"docs/a.md", "docs/000-a.md", "docs/x/a.md", "a.md", "docs/[x].md", "docs/b.md"}
	for _, pattern := range []string{"docs/*.md", "docs/000-*.md", "*", "*/*", "docs/[ab].md", "docs/[^a].md", `docs/\[x\].md`, "docs/?.md", "docs/**.md"} {
		for _, name := range names {
			want, _ := path.Match(pattern, name)
			if got := Match(pattern, name); got != want {
				t.Errorf("Match(%q, %q) = %v, path.Match says %v", pattern, name, got, want)
			}
		}
	}
}

// Many ** segments against a deep path do not take exponential time
func TestMatchManyRecursive(t *testing.T) {
	name := strings.Repeat("a/", 40) + "x.md"
	for _, tt := range []struct {
		last string
		want bool
	}{
		{"nope.md", false},
		{"x.md", true},
	} {
		pattern := strings.Repeat("**/a/", 20) + "**/" + tt.last
		done := make(chan bool, 1)
		go func() { done <- Match(pattern, name) }()
		select {
		case got := <-done:
			if got != tt.want {
				t.Errorf("Match(%q, %q) = %v, want %v", pattern, name, got, tt.want)
			}
		case <-time.After(time.Second):
			t.Fatalf("Match(%q, %q) did not finish in a second", pattern, name)
		}
	}
}

// Match agrees with a matcher that tries every number of directories for
// every **, on all short combinations of segments. Patterns without a **
// segment are left to TestMatchAsPathMatch: they are not split into segments.
func TestMatchAsReference(t *testing.T) {
	names := joined([]string{"a", "b", "ab", ""}, 4)
	for _, pattern := range joined([]string{"**", "*", "a", "b", "a*", "[ab]", "[", ""}, 4) {
		if !recursive(pattern) {
			continue
		}
		for _, name := range names {
			want := reference(strings.Split(pattern, "/"), strings.Split(name, "/"))
			if got := Match(pattern, name); got != want {
				t.Fatalf("Match(%q, %q) = %v, want %v", pattern, name, got, want)
			}
		}
	}
}

// reference is the definition of ** written out, exponential in the number of
// ** segments.
func reference(pat, name []string) bool {
	if len(pat) == 0 {
		return len(name) == 0
	}
	if pat[0] == "**" {
		return reference(pat[1:], name) || len(name) > 0 && reference(pat, name[1:])
	}
	if len(name) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], name[0])
	return ok && reference(pat[1:], name[1:])
}

// joined returns every path of 1 to n of the segments.
func joined(segments []string, n int) []string {
	level := segments
	all := segments
	for range n - 1 {
		var next []string
		for _, l := range level {
			for _, s := range segments {
				next = append(next, l+"/"+s)
			}
		}
		all = append(all, next...)
		level = next
	}
	return all
}

func TestValidate(t *testing.T) {
	for pattern, valid := range map[string]bool{
		"docs/*.md":    true,
		"**/AGENTS.md": true,
		"docs/**/*.md": true,
		"[":            false,
		"**/[":         false,
		"[/**":         false,
		`docs/\`:       false,
	} {
		if err := Validate(pattern); (err == nil) != valid {
			t.Errorf("Validate(%q) = %v, want valid %v", pattern, err, valid)
		}
	}
}

func TestHasMeta(t *testing.T) {
	for s, want := range map[string]bool{"docs": false, "docs/adr": false, "*.md": true, "a?": true, "[ab]": true} {
		if got := HasMeta(s); got != want {
			t.Errorf("HasMeta(%q) = %v, want %v", s, got, want)
		}
	}
}
