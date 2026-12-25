package safetext

import "testing"

func TestEscape(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"plain, 日本語\tand\nlines": "plain, 日本語\tand\nlines",
		"\x1b]0;title\a":         `\x1b]0;title\x07`,
		"\x00\v\f\r\x1f\x7f":     `\x00\x0b\x0c\x0d\x1f\x7f`,
		"\u0080\u0085\u009b":     `\u0080\u0085\u009b`,
		"\u00a0\ufffd":           "\u00a0\ufffd",
		"a\x9b2Jb\xff":           `a\x9b2Jb\xff`,
	} {
		if got := Escape(in); got != want {
			t.Errorf("Escape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestName(t *testing.T) {
	if got, want := Name("a\n\x1bb\r\n"), `a\x0a\x1bb\x0d\x0a`; got != want {
		t.Errorf("Name = %q, want %q", got, want)
	}
}

func TestDisarm(t *testing.T) {
	for in, want := range map[string]string{
		"::error file=a.md::x":           `\x3a:error file=a.md::x`,
		" \t\u3000::error::x":            " \t\u3000" + `\x3a:error::x`,
		"\ufeff::error::x":               "\ufeff" + `\x3a:error::x`,
		"::error:\u00ad:x":               `\x3a:error:` + "\u00ad:x",
		":::note":                        ":::note",
		"see std::string and ::error::x": "see std::string and ::error::x",
		"a ##[error]x ###[group]y":       `a ##\x5berror]x ###\x5bgroup]y`,
		"## [a](b)":                      "## [a](b)",
		"":                               "",
	} {
		if got := Disarm(in); got != want {
			t.Errorf("Disarm(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBlock(t *testing.T) {
	for in, want := range map[string]string{
		"one":                         "one",
		"one\n":                       "one",
		"one\n\n::error::two\na:1: x": "one\n\n    \\x3a:error::two\n    a:1: x",
		"::error::one\r::error::two":  `\x3a:error::one\x0d::error::two`,
		"\n::error::x":                "\n    \\x3a:error::x",
	} {
		if got := Block(in); got != want {
			t.Errorf("Block(%q) = %q, want %q", in, got, want)
		}
	}
}
