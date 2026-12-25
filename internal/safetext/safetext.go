// Package safetext makes text safe to print where people and CI systems read
// it line by line. The documents, the answers of a judge and the policies may
// come from someone else than the user, and what they say must neither control
// the terminal nor pass for a line of regomark or for a command to the CI
// system. What it replaces is written as an escape, such as \x1b, for people
// to read; the escapes are not meant to be undone.
package safetext

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// indent goes before every line of a block but the first.
const indent = "    "

// Escape replaces the control characters in s, except newlines and tabs: C0
// and DEL as \x1b, C1 as \u009b. A byte that is not UTF-8 is written as \x9b,
// since a terminal may take it for a C1 character.
func Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1, r < 0x80 && unicode.IsControl(r) && r != '\n' && r != '\t':
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r >= 0x80 && unicode.IsControl(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// Name is Escape for what must stay on one line, such as a path: it replaces
// newlines too.
func Name(s string) string {
	return strings.ReplaceAll(Escape(s), "\n", `\x0a`)
}

// Disarm changes a line that GitHub Actions would run as a workflow command,
// which it looks for in standard output and standard error alike:
//
//   - ::error::message, with white space before it or not. Whether a second ::
//     follows is not looked at, since the runner ignores characters such as a
//     soft hyphen between its colons. A line that starts with ::: is no
//     command, as the name of one would start with a colon.
//   - ##[error]message, the older form, anywhere in the line.
func Disarm(line string) string {
	line = strings.ReplaceAll(line, "##[", `##\x5b`)
	// The runner drops a byte order mark at the start of the output
	rest := strings.TrimLeftFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' })
	if strings.HasPrefix(rest, "::") && !strings.HasPrefix(rest, ":::") {
		line = line[:len(line)-len(rest)] + `\x3a` + rest[1:]
	}
	return line
}

// Block makes s, a message of one line or more, safe to print from the start
// of a line: escaped, with every line after the first indented, so that none
// looks like a line of its own, and without workflow commands. A newline at
// the end is dropped.
func Block(s string) string {
	lines := strings.Split(strings.TrimSuffix(Escape(s), "\n"), "\n")
	for i, line := range lines {
		if i > 0 && line != "" {
			line = indent + line
		}
		lines[i] = Disarm(line)
	}
	return strings.Join(lines, "\n")
}
