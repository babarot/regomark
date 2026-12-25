// Package report writes the violations in the formats regomark check offers.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/babarot/regomark/internal/policy"
	"github.com/babarot/regomark/internal/safetext"
)

// Formats are the names --format accepts.
var Formats = []string{"text", "pretty", "github", "json", "sarif"}

// Write writes the violations, already sorted, in the format; ruleIDs are the
// rule IDs the policy set declares, which sarif lists. pretty wraps the
// messages to width cells, or not at all if width is 0.
func Write(w io.Writer, format string, ruleIDs []string, vs []policy.Violation, width int) error {
	switch format {
	case "text":
		return text(w, vs)
	case "pretty":
		return Pretty(w, vs, width)
	case "github":
		return github(w, vs)
	case "json":
		return jsonFormat(w, vs)
	case "sarif":
		return sarif(w, ruleIDs, vs)
	default:
		return fmt.Errorf("unknown format %q (want one of %s)", format, strings.Join(Formats, ", "))
	}
}

// text writes a line per violation, as compilers do:
//
//	path:line: [rule] message
//	path:line: warning: [rule] message
//
// The other lines of a message are indented, and control characters and
// workflow commands of GitHub Actions are escaped: what a policy reports can
// be text of a document or a judge.
func text(w io.Writer, vs []policy.Violation) error {
	for _, v := range vs {
		prefix := ""
		if v.Severity == policy.Warn {
			prefix = "warning: "
		}
		block := safetext.Block(fmt.Sprintf("%s:%d: %s[%s] %s", safetext.Name(v.Path), v.Line, prefix, safetext.Name(v.Rule), v.Message))
		if _, err := fmt.Fprintln(w, block); err != nil {
			return err
		}
	}
	return nil
}

// github writes workflow commands, which GitHub Actions shows as annotations
// on the lines.
func github(w io.Writer, vs []policy.Violation) error {
	for _, v := range vs {
		cmd := "error"
		if v.Severity == policy.Warn {
			cmd = "warning"
		}
		if _, err := fmt.Fprintf(w, "::%s file=%s,line=%d,title=%s::%s\n",
			cmd, escapeProperty(v.Path), v.Line, escapeProperty(v.Rule), escapeData("["+v.Rule+"] "+v.Message)); err != nil {
			return err
		}
	}
	return nil
}

// escapeData escapes the message of a workflow command.
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// escapeProperty escapes a property value of a workflow command.
func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

// jsonFormat writes the violations as a JSON array.
func jsonFormat(w io.Writer, vs []policy.Violation) error {
	if vs == nil {
		vs = []policy.Violation{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(vs)
}
