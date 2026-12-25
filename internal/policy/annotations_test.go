package policy

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/regomark/internal/input"
)

// metadataCall is a rule that makes OPA read the annotations of every module.
const metadataCall = `package docs

warn contains {"rule": "B", "path": "docs/a.md", "line": 1, "message": rego.metadata.rule().title} if false
`

// A schemas annotation is refused in every form and scope, whether or not a
// policy calls rego.metadata, without which OPA would not read it.
func TestLoadSchemasAnnotation(t *testing.T) {
	const (
		inline = `input: {"type": "object"}`
		rule   = "deny contains 1 if false\n"
	)
	block := func(scope, schema string) string {
		if scope != "" {
			scope = "# scope: " + scope + "\n"
		}
		return "# METADATA\n# title: T\n" + scope + "# schemas:\n#   - " + schema + "\n"
	}
	onRule := func(scope, schema string) map[string]string {
		return map[string]string{"r.rego": "package docs\n\n" + block(scope, schema) + rule}
	}
	onPackage := func(scope string) map[string]string {
		return map[string]string{"r.rego": block(scope, inline) + "package docs\n\n" + rule}
	}
	tests := []struct {
		name  string
		files map[string]string
		want  string // where the error points
	}{
		{"inline", onRule("", inline), "policy/r.rego:3"},
		{"reference", onRule("", "input: schema.input"), "policy/r.rego:3"},
		{"rule scope", onRule("rule", inline), "policy/r.rego:3"},
		{"document scope", onRule("document", inline), "policy/r.rego:3"},
		{"package scope", onPackage("package"), "policy/r.rego:1"},
		{"subpackages scope", onPackage("subpackages"), "policy/r.rego:1"},
		{"second block", map[string]string{
			"r.rego": "package docs\n\n# METADATA\n# title: T\n" + rule + "\n" + block("", inline) + rule,
		}, "policy/r.rego:7"},
		{"library", map[string]string{
			"r.rego":        "package docs\n\nimport data.lib.util\n\ndeny contains 1 if util.x\n",
			"lib/util.rego": "package lib.util\n\n" + block("", inline) + "x := false\n",
		}, "policy/lib/util.rego:3"},
	}
	for _, tt := range tests {
		for _, call := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/call=%t", tt.name, call), func(t *testing.T) {
				files := map[string]string{"schema.rego": schemaRego}
				maps.Copy(files, tt.files)
				if call {
					files["call.rego"] = metadataCall
				}
				_, err := Load(write(t, files), "policy", "docs")
				if err == nil {
					t.Fatal("the policies were loaded")
				}
				if want := tt.want + ": a schemas annotation is not allowed"; !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not have %q", err, want)
				}
			})
		}
	}
}

// The error must not tell what a $ref names: not whether the file exists, nor
// anything in it.
func TestSchemasAnnotationOpensNoFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret"), []byte("Secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, name := range []string{"secret", "missing"} {
		root := write(t, map[string]string{"schema.rego": schemaRego, "r.rego": fmt.Sprintf(`package docs

# METADATA
# title: T
# schemas:
#   - input.documents: {"$ref": %q}
deny contains {"rule": "A", "path": "docs/a.md", "line": 1, "message": rego.metadata.rule().title} if {
	input.documents.nope
}
`, "file://"+filepath.ToSlash(filepath.Join(dir, name)))})
		s, err := Load(root, "policy", "docs")
		if err == nil {
			_, err = s.Eval(t.Context(), testInput(), nil, &bytes.Buffer{})
		}
		if err == nil {
			t.Fatalf("%s: the policy was evaluated", name)
		}
		got = append(got, err.Error())
	}
	if got[0] != got[1] {
		t.Errorf("the errors tell the files apart:\n%s\n%s", got[0], got[1])
	}
}

// OPA takes any comment that starts with METADATA as a block, so the error has
// to tell the author of an ordinary comment why it is read as YAML.
func TestLoadUnreadableMetadata(t *testing.T) {
	const rule = "deny contains 1 if false\n"
	tests := []struct{ name, src, line string }{
		{"invalid YAML", "package docs\n\n# METADATA\n# title: [not closed\n" + rule, "policy/r.rego:4"},
		{"ordinary comment", "package docs\n\n# METADATA for this rule is in the docs\n" + rule, "policy/r.rego:3"},
		{"above an import", "package docs\n\n# METADATA\n# title: T\nimport rego.v1\n\n" + rule, "policy/r.rego:3"},
		{"above nothing", "package docs\n\n" + rule + "\n# METADATA\n# title: T\n", "policy/r.rego:5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(write(t, map[string]string{"schema.rego": schemaRego, "r.rego": tt.src}), "policy", "docs")
			if err == nil {
				t.Fatal("the policies were loaded")
			}
			for _, want := range []string{tt.line + ": ", "a comment that starts with METADATA"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not have %q", err, want)
				}
			}
		})
	}
}

// The other annotations go on working.
func TestEvalAnnotations(t *testing.T) {
	const src = `package docs

# METADATA
# title: T
# custom:
#   hint: H
deny contains {"rule": "A", "path": "docs/a.md", "line": 1, "message": message} if {
	message := sprintf("%s %s", [rego.metadata.rule().custom.hint, rego.metadata.chain()[0].annotations.title])
}
`
	res, err := load(t, map[string]string{"schema.rego": schemaRego, "r.rego": src}).Eval(t.Context(), testInput(), nil, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Violations) != 1 || res.Violations[0].Message != "H T" {
		t.Errorf("violations = %+v, want one with the message H T", res.Violations)
	}

	// OPA refuses two package annotations of one package, but only once it
	// reads them; without a rego.metadata call they have always been fine
	s := load(t, map[string]string{
		"schema.rego": "# METADATA\n# title: S\n" + schemaRego,
		"r.rego":      "# METADATA\n# title: R\npackage docs\n\ndeny contains 1 if false\n",
	})
	if _, err := s.Eval(t.Context(), testInput(), []input.Judgment{}, &bytes.Buffer{}); err != nil {
		t.Errorf("package annotations in two files: %v", err)
	}
}
