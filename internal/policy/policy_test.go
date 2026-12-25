package policy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/babarot/regomark/internal/input"
)

const schemaRego = `package docs

schema_version := 4

rule_ids := {"A", "B"}
`

// write lays out a policy directory "policy" in a new root.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, "policy", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func testInput() *input.Input {
	return &input.Input{SchemaVersion: input.SchemaVersion, Root: ".", Documents: []input.Document{{
		Path: "docs/a.md", Name: "a.md", Meta: map[string]any{},
		Blocks: []input.Block{{Kind: "heading", Level: 1, Line: 1, EndLine: 1, Text: "A"}, {Kind: "paragraph", Line: 3, EndLine: 3, Text: "x"}},
		Links:  []input.Link{},
	}}, Files: []input.File{}, Judgments: []input.Judgment{}}
}

// newInput returns testInput as the policy set takes it.
func newInput(t *testing.T) *Input {
	t.Helper()
	in, err := NewInput(testInput())
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestLoadPackageRules(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  []string // substrings of the error; none means Load succeeds
	}{
		{"valid", map[string]string{
			"schema.rego":      schemaRego,
			"rules.rego":       "package docs\nimport data.lib.util\nwarn contains 1 if util.x\n",
			"lib/util.rego":    "package lib.util\nimport data.lib.base\nx := base.y\n",
			"lib/base.rego":    "package lib.base\ny := true\n",
			"rules_test.rego":  "package other_test\ntest_x if true\n",
			"sub/more.rego":    "package docs\ndeny contains 1 if false\n",
			"README.md":        "not rego",
			"lib/x_test.rego":  "package lib.unused_test\n",
			"lib/sub/top.rego": "package lib.util.sub\nq := 1\n",
		}, nil},
		{"child package", map[string]string{"schema.rego": schemaRego, "x.rego": "package docs.x\ndeny contains 1 if true\n"},
			[]string{"policy/x.rego: package docs.x must be docs"}},
		{"other package", map[string]string{"schema.rego": "package adr\nschema_version := 4\n"},
			[]string{"policy/schema.rego: package adr must be docs"}},
		{"neither deny nor warn", map[string]string{"schema.rego": schemaRego, "x.rego": "package docs\ndenies contains 1 if true\n"},
			[]string{"policy/x.rego: defines none of deny, warn and questions"}},
		{"library defines deny and warn", map[string]string{
			"rules.rego":    "package docs\nimport data.lib.util\ndeny contains 1 if util.x\n",
			"lib/util.rego": "package lib.util\nx := true\ndeny contains 1 if true\nwarn contains 1 if true\n",
		}, []string{"policy/lib/util.rego: a library module in lib/ must not define deny or warn"}},
		{"library with a default deny", map[string]string{
			"rules.rego":    "package docs\nimport data.lib.util\ndeny contains 1 if util.x\n",
			"lib/util.rego": "package lib.util\nx := true\ndefault deny := set()\n",
		}, []string{"policy/lib/util.rego: a library module in lib/ must not define deny"}},
		{"library imported by nobody", map[string]string{
			"rules.rego":    "package docs\ndeny contains 1 if true\n",
			"lib/util.rego": "package lib.util\nimport data.lib.util\nx := true\n",
		}, []string{"policy/lib/util.rego: no other module imports the library package lib.util"}},
		{"misspelled rule beside the declarations", map[string]string{
			"schema.rego": schemaRego + "denies contains 1 if true\n", "rules.rego": "package docs\ndeny contains 1 if false\n",
		}, []string{"policy/schema.rego: defines none of deny, warn and questions"}},
		{"declarations in any file name", map[string]string{
			"ids.rego": schemaRego, "rules.rego": "package docs\ndeny contains 1 if false\n",
		}, nil},
		{"default deny beside a misspelled rule", map[string]string{
			"schema.rego": schemaRego, "x.rego": "package docs\ndefault deny := set()\ndenies contains 1 if true\n",
		}, []string{"policy/x.rego: defines none of deny, warn and questions"}},
		{"declarations only", map[string]string{"schema.rego": schemaRego},
			[]string{"no module in policy defines deny or warn in package docs"}},
		{"deny as a function", map[string]string{"schema.rego": schemaRego, "x.rego": "package docs\n\ndeny(doc) := 1 if doc\n"},
			[]string{"policy/x.rego:3: deny must be a set of violations, not a function"}},
		{"every error at once", map[string]string{
			"a.rego": "package a\n", "b.rego": "package docs\n",
		}, []string{"package a must be docs", "b.rego: defines none"}},
		{"no files", map[string]string{"x_test.rego": "package docs_test\n"}, []string{"no .rego files in policy"}},
		{"syntax error", map[string]string{"x.rego": "package docs\ndeny contains if\n"}, []string{"policy/x.rego"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(write(t, tt.files), "policy", "docs")
			if len(tt.want) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("Load succeeded")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %v, want one containing %q", err, w)
				}
			}
		})
	}
}

func TestLoadMissingDirectory(t *testing.T) {
	if _, err := Load(t.TempDir(), "policy", "docs"); err == nil || !strings.Contains(err.Error(), "policy does not exist") {
		t.Errorf("error = %v", err)
	}
}

func TestLoadSymlinkedDirectory(t *testing.T) {
	root := write(t, map[string]string{"schema.rego": schemaRego, "rules.rego": "package docs\ndeny contains 1 if false\n"})
	if err := os.Symlink("policy", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "link", "docs"); err != nil {
		t.Error(err)
	}
}

func TestLoadSymlinkedDirectoryInside(t *testing.T) {
	root := write(t, map[string]string{"schema.rego": schemaRego, "rules.rego": "package docs\ndeny contains 1 if false\n"})
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "x.rego"), []byte("package docs\ndenies contains 1 if true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../shared", filepath.Join(root, "policy", "extra")); err != nil {
		t.Fatal(err)
	}
	_, err := Load(root, "policy", "docs")
	if err == nil || !strings.Contains(err.Error(), "policy/extra is a symbolic link to a directory") {
		t.Errorf("error = %v", err)
	}
}

func TestLoadDanglingSymlink(t *testing.T) {
	for _, name := range []string{"extra", "extra.rego", "notes.txt"} {
		t.Run(name, func(t *testing.T) {
			root := write(t, map[string]string{"schema.rego": schemaRego, "rules.rego": "package docs\ndeny contains 1 if false\n"})
			if err := os.Symlink("../gone", filepath.Join(root, "policy", name)); err != nil {
				t.Fatal(err)
			}
			_, err := Load(root, "policy", "docs")
			want := "policy/" + name + " is a symbolic link whose target cannot be read"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want one containing %q", err, want)
			}
		})
	}
}

// TestLoadSymlinkOutOfReach checks that no policy is read from outside the
// repository or from .git.
func TestLoadSymlinkOutOfReach(t *testing.T) {
	const rules = "package docs\ndeny contains 1 if false\n"
	const (
		outside = " resolves to a path outside the repository"
		inGit   = " resolves to a path in .git"
	)
	for name, tt := range map[string]struct {
		link, target string // OUT is a directory outside the repository
		dir          string // default: policy
		want         string // the error, or none
	}{
		"file outside":            {link: "policy/x.rego", target: "OUT/rules.rego", want: "policy/x.rego" + outside},
		"file outside, not there": {link: "policy/x.rego", target: "OUT/gone.rego", want: "policy/x.rego" + outside},
		"directory link outside":  {link: "policy/extra", target: "OUT", want: "policy/extra" + outside},
		"other file outside":      {link: "policy/notes.txt", target: "OUT/rules.rego", want: "policy/notes.txt" + outside},
		"file in .git":            {link: "policy/x.rego", target: "../.git/rules.rego", want: "policy/x.rego" + inGit},
		"file inside":             {link: "policy/x.rego", target: "../shared/lib.rego"},
		"policy outside":          {link: "link", target: "OUT", dir: "link", want: "link" + outside},
		"policy in .git":          {link: "link", target: ".git", dir: "link", want: "link" + inGit},
		"policy is .git":          {dir: ".git", want: ".git" + inGit},
		"policy above .git":       {dir: ".", want: ".git/rules.rego" + inGit},
	} {
		t.Run(name, func(t *testing.T) {
			root := write(t, map[string]string{"schema.rego": schemaRego, "rules.rego": rules})
			out := t.TempDir()
			for _, p := range []string{filepath.Join(out, "rules.rego"), filepath.Join(root, ".git", "rules.rego"), filepath.Join(root, "shared", "lib.rego")} {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(rules), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tt.link != "" {
				if err := os.Symlink(strings.Replace(tt.target, "OUT", out, 1), filepath.Join(root, filepath.FromSlash(tt.link))); err != nil {
					t.Fatal(err)
				}
			}
			dir := tt.dir
			if dir == "" {
				dir = "policy"
			}
			_, err := Load(root, dir, "docs")
			if tt.want == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if err == nil || err.Error() != "policy: "+tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestEval(t *testing.T) {
	root := write(t, map[string]string{
		"schema.rego": schemaRego,
		"rules.rego": `package docs

deny contains {"rule": "A", "path": d.path, "line": b.line, "message": b.text} if {
	some d in input.documents
	some b in d.blocks
}

warn contains {"rule": "B", "path": "docs/a.md", "line": 1, "message": "w"} if print("hello")
`,
	})
	set, err := Load(root, "policy", "docs")
	if err != nil {
		t.Fatal(err)
	}
	var printed bytes.Buffer
	res, err := set.Eval(context.Background(), newInput(t), nil, &printed)
	if err != nil {
		t.Fatal(err)
	}
	want := []Violation{
		{Rule: "A", Severity: Deny, Path: "docs/a.md", Line: 1, Message: "A"},
		{Rule: "B", Severity: Warn, Path: "docs/a.md", Line: 1, Message: "w"},
		{Rule: "A", Severity: Deny, Path: "docs/a.md", Line: 3, Message: "x"},
	}
	if !reflect.DeepEqual(res.Violations, want) {
		t.Errorf("violations:\n got %+v\nwant %+v", res.Violations, want)
	}
	if !reflect.DeepEqual(res.RuleIDs, []string{"A", "B"}) {
		t.Errorf("rule IDs = %v", res.RuleIDs)
	}
	if !res.Denied() {
		t.Error("Denied = false")
	}
	if !strings.Contains(printed.String(), "hello") {
		t.Errorf("print output = %q", printed.String())
	}

	if err := res.Skip([]string{"A"}); err != nil {
		t.Fatal(err)
	}
	if len(res.Violations) != 1 || res.Denied() {
		t.Errorf("after skipping A: %+v", res.Violations)
	}
	if err := res.Skip([]string{"C"}); err == nil || !strings.Contains(err.Error(), "unknown rule ID C") {
		t.Errorf("Skip(C) error = %v", err)
	}
}

func TestEvalErrors(t *testing.T) {
	tests := []struct {
		name, schema, rules, want string
	}{
		{"schema version mismatch", "package docs\nschema_version := 1\nrule_ids := {\"A\"}\n", "", "written for input schema version 1"},
		{"schema version not a number", "package docs\nschema_version := \"1\"\nrule_ids := {\"A\"}\n", "", "not an integer"},
		{"no schema version", "package docs\nrule_ids := {\"A\"}\n", "", "does not define schema_version"},
		{"no rule IDs", "package docs\nschema_version := 4\n", "", "rule_ids: not defined"},
		{"rule IDs not strings", "package docs\nschema_version := 4\nrule_ids := {1}\n", "", "must be a set of non-empty strings"},
		{"not an object", schemaRego, `deny contains "x" if true`, "must be an object"},
		{"missing message", schemaRego, `deny contains {"rule": "A", "path": "a", "line": 1} if true`, "message is missing"},
		{"empty path", schemaRego, `deny contains {"rule": "A", "path": "", "line": 1, "message": "m"} if true`, "path must be a non-empty string"},
		{"line 0", schemaRego, `deny contains {"rule": "A", "path": "a", "line": 0, "message": "m"} if true`, "line must be an integer from 1"},
		{"fractional line", schemaRego, `deny contains {"rule": "A", "path": "a", "line": 1.5, "message": "m"} if true`, "line must be an integer from 1"},
		{"severity field", schemaRego, `warn contains {"rule": "A", "path": "a", "line": 1, "message": "m", "severity": "warn"} if true`, `unknown field "severity"`},
		{"unknown rule", schemaRego, `warn contains {"rule": "Z", "path": "a", "line": 1, "message": "m"} if true`, `rule "Z" is not in rule_ids`},
		{"warn not a set", schemaRego, `warn := {"a": 1}`, "data.docs.warn: must be a set, not object"},
		{"input type error", schemaRego, `deny contains 1 if input.documents[_].titel`, "undefined ref"},
		{"builtin error", schemaRego, `deny contains {"rule": "A", "path": "a", "line": to_number("x"), "message": "m"} if true`, "to_number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules := tt.rules
			if rules == "" {
				rules = "deny contains 1 if false"
			}
			root := write(t, map[string]string{"schema.rego": tt.schema, "rules.rego": "package docs\n\n" + rules + "\n"})
			set, err := Load(root, "policy", "docs")
			if err != nil {
				t.Fatal(err)
			}
			_, err = set.Eval(context.Background(), newInput(t), nil, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

// TestInputTypeCheckReach pins how far README.md says the type check of the
// input fields goes. When OPA comes to check more, README.md is to follow.
func TestInputTypeCheckReach(t *testing.T) {
	tests := []struct {
		name, cond string
		checked    bool
	}{
		{"followed from input", `some b in doc.blocks; b.knd == "heading"`, true},
		{"argument of a function", `some b in doc.blocks; is_heading(b)`, false},
		{"variable of every", `every b in doc.blocks { b.knd == "heading" }`, false},
		{"key of meta", `doc.meta.staus == "accepted"`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules := "package docs\n\ndeny contains {\"rule\": \"A\", \"path\": doc.path, \"line\": 1, \"message\": \"m\"} if {\n\tsome doc in input.documents\n\t" + tt.cond + "\n}\n"
			if strings.Contains(tt.cond, "is_heading") {
				rules += "\nis_heading(b) if b.knd == \"heading\"\n"
			}
			set, err := Load(write(t, map[string]string{"schema.rego": schemaRego, "rules.rego": rules}), "policy", "docs")
			if err != nil {
				t.Fatal(err)
			}
			res, err := set.Eval(context.Background(), newInput(t), nil, &bytes.Buffer{})
			if tt.checked {
				if err == nil || !strings.Contains(err.Error(), "undefined ref") {
					t.Errorf("error = %v, want an undefined ref", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Violations) != 0 {
				t.Errorf("violations = %+v, want none", res.Violations)
			}
		})
	}
}

func TestSort(t *testing.T) {
	vs := []Violation{
		{Rule: "B", Severity: Warn, Path: "b.md", Line: 1, Message: "m"},
		{Rule: "A", Severity: Warn, Path: "a.md", Line: 2, Message: "m"},
		{Rule: "B", Severity: Deny, Path: "a.md", Line: 2, Message: "m"},
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 10, Message: "m"},
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 2, Message: "n"},
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 2, Message: "m"},
	}
	Sort(vs)
	want := []Violation{
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 2, Message: "m"},
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 2, Message: "n"},
		{Rule: "B", Severity: Deny, Path: "a.md", Line: 2, Message: "m"},
		{Rule: "A", Severity: Warn, Path: "a.md", Line: 2, Message: "m"},
		{Rule: "A", Severity: Deny, Path: "a.md", Line: 10, Message: "m"},
		{Rule: "B", Severity: Warn, Path: "b.md", Line: 1, Message: "m"},
	}
	if !reflect.DeepEqual(vs, want) {
		t.Errorf("sorted:\n got %+v\nwant %+v", vs, want)
	}
}

func TestLoadDataRefs(t *testing.T) {
	lib := "package lib.h\n\nallowed := {\"Accepted\"}\n\nf(x) := x\n"
	tests := []struct {
		name, rules, want string // want empty: Load succeeds
	}{
		{"alias typo", `import data.lib.h
deny contains 1 if not "Proposed" in h.alowed`, "policy/rules.rego:4: data.lib.h.alowed is not defined by any loaded module"},
		{"missing package", `import data.lib.h
deny contains 1 if data.lib.nothing.here == 1`, "policy/rules.rego:4: data.lib.nothing.here is not defined"},
		{"same package typo through data", `import data.lib.h
deny contains 1 if count(data.docs.rule_id) > 0`, "data.docs.rule_id is not defined"},
		{"defined", `import data.lib.h
deny contains x if {
	data.lib.h.allowed[x]
	h.allowed["Accepted"]
	count(h) > 0
	data.lib
	h.f(1) == 1
	data[_]
	count(data.docs.deny) >= 0
}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := write(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": lib, "rules.rego": "package docs\n\n" + tt.rules + "\n"})
			_, err := Load(root, "policy", "docs")
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}
