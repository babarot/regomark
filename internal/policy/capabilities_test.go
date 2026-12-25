package policy

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"
)

func TestAllowedBuiltinsExist(t *testing.T) {
	known := map[string]bool{}
	for _, b := range ast.CapabilitiesForThisVersion().Builtins {
		known[b.Name] = true
	}
	seen := map[string]bool{}
	for _, name := range allowedBuiltins {
		if !known[name] {
			t.Errorf("%s is not a built-in function of OPA", name)
		}
		if seen[name] {
			t.Errorf("%s is listed twice", name)
		}
		seen[name] = true
	}
}

func TestCapabilities(t *testing.T) {
	c := capabilities()
	if len(c.Builtins) != len(allowedBuiltins) {
		t.Errorf("got %d built-in functions, want %d", len(c.Builtins), len(allowedBuiltins))
	}
	if c.AllowNet == nil || len(c.AllowNet) > 0 {
		t.Errorf("AllowNet = %#v, want empty and not nil", c.AllowNet)
	}
	// OPA marks what depends on more than its arguments; of those, only
	// the clock, random sources, the metadata of the policy itself and tokens,
	// which use the clock and random sources, are fine
	fine := []string{"io.jwt.decode_verify", "io.jwt.encode_sign", "io.jwt.encode_sign_raw", "rand.intn", "rego.metadata.rule", "time.now_ns", "uuid.rfc4122"}
	for _, b := range c.Builtins {
		if b.Nondeterministic && !slices.Contains(fine, b.Name) {
			t.Errorf("%s is nondeterministic and allowed", b.Name)
		}
	}
}

// Policies that try to get out must fail to compile, and reach nothing.
func TestEvalForbiddenBuiltins(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	schema := filepath.Join(t.TempDir(), "schema.json")
	if err := os.WriteFile(schema, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct{ name, want, expr string }{
		{"http.send", "undefined function http.send", fmt.Sprintf(`http.send({"method": "GET", "url": %q})`, srv.URL)},
		{"lookup", "undefined function net.lookup_ip_addr", `net.lookup_ip_addr("localhost")`},
		{"schema over http", "undefined function json.match_schema", fmt.Sprintf(`json.match_schema({}, {"$ref": %q})`, srv.URL)},
		{"schema from a file", "undefined function json.match_schema", fmt.Sprintf(`json.match_schema({}, {"$ref": %q})`, "file://"+filepath.ToSlash(schema))},
		{"verify schema", "undefined function json.verify_schema", fmt.Sprintf(`json.verify_schema({"$ref": %q})`, srv.URL)},
		{"runtime", "undefined function opa.runtime", `opa.runtime()`},
		{"through with", "var http is unsafe", fmt.Sprintf(`count({"method": "GET", "url": %q}) with count as http.send`, srv.URL)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := load(t, map[string]string{"r.rego": fmt.Sprintf(`package docs

schema_version := 4

rule_ids := {"A"}

warn contains {"rule": "A", "path": "a.md", "line": 1, "message": sprintf("%%v", [x])} if {
	x := %s
}
`, tt.expr)})
			_, err := s.Eval(t.Context(), newInput(t), nil, io.Discard)
			if err == nil {
				t.Fatal("the policy was evaluated")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not have %q", err, tt.want)
			}
		})
	}
	if n := requests.Load(); n > 0 {
		t.Errorf("the policies made %d requests", n)
	}
}

// The reference check leaves policies that do not compile to the evaluation, so
// a print it could not compile would turn it off.
func TestLoadDataRefsWithPrint(t *testing.T) {
	root := write(t, map[string]string{"r.rego": `package docs

deny contains 1 if {
	print("here")
	data.lib.nothing.here == 1
}
`})
	_, err := Load(root, "policy", "docs")
	if err == nil || !strings.Contains(err.Error(), "data.lib.nothing.here is not defined") {
		t.Errorf("error = %v, want the undefined reference", err)
	}
}

// Load and Questions go without the print calls, so nothing in one is an error
// there. Eval keeps them: one that does not compile stops it, and so does one
// whose built-in function fails, but not one with an undefined value.
func TestErrorsInPrint(t *testing.T) {
	for _, tt := range []struct{ name, arg, want string }{
		{"undefined reference", "data.lib.nothing", ""},
		{"undeclared variable", "nothing", "var nothing is undeclared"},
		{"failing built-in function", `to_number("x")`, "eval_builtin_error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := load(t, map[string]string{"schema.rego": schemaRego, "r.rego": "package docs\n\ndeny contains 1 if {\n\tprint(" + tt.arg + ")\n\tfalse\n}\n"})
			if _, err := s.Questions(t.Context(), newInput(t)); err != nil {
				t.Errorf("Questions: %v", err)
			}
			_, err := s.Eval(t.Context(), newInput(t), nil, io.Discard)
			if tt.want == "" && err != nil {
				t.Errorf("Eval: %v", err)
			}
			if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("Eval: error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestPrintHostile(t *testing.T) {
	s := load(t, map[string]string{"schema.rego": schemaRego, "r.rego": `package docs

deny contains 1 if {
	print("::error::one\u001b[2K\n::error::two", "##[error]three")
	false
}
`})
	var b strings.Builder
	if _, err := s.Eval(t.Context(), newInput(t), nil, &b); err != nil {
		t.Fatal(err)
	}
	if want := `\x3a:error::one\x1b[2K` + "\n" + `    \x3a:error::two ##\x5berror]three` + "\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}
