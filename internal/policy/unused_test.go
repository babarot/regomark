package policy

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

const unusedLib = "package lib.h\n\nf(x) := x\n\nnot_used_in_lib := 1\n"

// rulesUsing puts rules under a module that uses the library lib.h, from
// line 7 on.
func rulesUsing(rules string) string {
	return "package docs\n\nimport data.lib.h\n\ndeny contains 1 if h.f(1) == 2\n\n" + rules + "\n"
}

func TestLoadUnusedRules(t *testing.T) {
	const why = ", and regomark collects only deny, warn and questions; a rule for the tests belongs in a _test.rego file"
	tests := []struct {
		name, rules string
		want        []string // the errors, in order, without the reason
	}{
		{"beside deny", "dney contains 1 if true", []string{"policy/rules.rego:7: no rule uses dney"}},
		{"function", "f(x) := x", []string{"policy/rules.rego:7: no rule uses f"}},
		{"every definition", "dney contains 1\n\ndney contains 2 if false\n\nwran contains 1", []string{
			"policy/rules.rego:7: no rule uses dney", "policy/rules.rego:9: no rule uses dney", "policy/rules.rego:11: no rule uses wran",
		}},
		{"default alone", "default dney := set()", []string{"policy/rules.rego:7: no rule uses dney"}},
		{"reference head", "dney.a contains 1", []string{"policy/rules.rego:7: no rule uses dney"}},
		{"with a helper of its own", "dney contains 1 if helper\n\nhelper := true", []string{"policy/rules.rego:7: no rule uses dney"}},
		{"name of a local variable", "v := 1\n\nwarn contains 1 if {\n\tv := 2\n\tv == 3\n}", []string{"policy/rules.rego:7: no rule uses v"}},
		{"name of an argument", "v := 1\n\nwarn contains 1 if g(2) == 3\n\ng(v) := v", []string{"policy/rules.rego:7: no rule uses v"}},
		{"test outside _test.rego", "test_a if true", []string{"policy/rules.rego:7: no rule uses test_a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(write(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": unusedLib, "rules.rego": rulesUsing(tt.rules)}), "policy", "docs")
			want := strings.Join(tt.want, why+"\n") + why
			if err == nil || err.Error() != want {
				t.Errorf("error:\n%v\nwant:\n%s", err, want)
			}
		})
	}

	t.Run("only imported", func(t *testing.T) {
		_, err := Load(write(t, map[string]string{
			"schema.rego": schemaRego, "a.rego": "package docs\n\nimport data.docs.dney\n\ndeny contains 1 if false\n",
			"b.rego": "package docs\n\nwarn contains 1 if false\n\ndney contains 1 if true\n",
		}), "policy", "docs")
		if want := "policy/b.rego:5: no rule uses dney" + why; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	})
}

// TestLoadUsedRules checks that no rule in use is refused. Each case is also
// evaluated: when the modules do not compile, Load leaves them to the
// evaluation without looking for unused rules.
func TestLoadUsedRules(t *testing.T) {
	tests := []struct{ name, rules string }{
		{"through helpers", "warn contains 1 if a\n\na if b(2)\n\nb(x) if x == 3\n\nb(x) if x == 4"},
		{"nested call", "warn contains 1 if count(a(a(1))) > 1\n\na(x) := [x]"},
		{"in the head", "warn contains {\"a\": v} if false\n\nv := 1"},
		{"in else", "warn contains 1 if a\n\na := false if false\n\nelse := b\n\nb := false"},
		{"in every", "warn contains 1 if {\n\tevery x in a { x == b }\n\tfalse\n}\n\na := [1]\n\nb := 1"},
		{"in a comprehension", "warn contains 1 if count({x: b | some x in a}) > 5\n\na := [1]\n\nb := 1"},
		{"in a template string", "warn contains $\"{a}\" if false\n\na := 1"},
		{"negated", "warn contains 1 if not a\n\na := true"},
		{"default", "warn contains 1 if not a\n\ndefault a := true\n\na := false if false"},
		{"target of with", "warn contains 1 if {\n\ta == 3 with data.docs.b as 1\n}\n\na := 1\n\nb := 2"},
		{"value of with", "warn contains 1 if {\n\ta(1) == 3 with count as b\n}\n\na(x) := count([x])\n\nb(_) := 1"},
		{"full path", "warn contains 1 if data.docs[\"a\"] == 2\n\na := 1"},
		// The names are those of the rules, without what follows in the head
		{"one of a reference head", "warn contains 1 if a.x == 2\n\na.x := 1\n\na.y := 2"},
		// The compiler drops print calls unless it is told to keep them
		{"only in print", "warn contains 1 if {\n\tprint(a, b(1))\n\tfalse\n}\n\na := 1\n\nb(x) := x"},
	}
	eval := func(t *testing.T, files map[string]string) {
		t.Helper()
		set, err := Load(write(t, files), "policy", "docs")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := set.Eval(context.Background(), newInput(t), nil, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eval(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": unusedLib, "rules.rego": rulesUsing(tt.rules)})
		})
	}
	// A reference that stops at the package, or above it, may use any rule
	for name, ref := range map[string]string{
		"the package": "data.docs", "the package by a variable": "data.docs[input.root]",
		"above the package by a variable": "data[input.root].a",
	} {
		t.Run("library reads "+name, func(t *testing.T) {
			eval(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": unusedLib + "\nany_rule(_) := " + ref + "\n", "rules.rego": rulesUsing("a := 1")})
		})
	}
	t.Run("only by a library", func(t *testing.T) {
		eval(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": unusedLib + "\ng := data.docs.a\n", "rules.rego": rulesUsing("a := 1")})
	})
}

// Rules that use only each other are no error of Load, since OPA refuses them.
func TestUnusedRecursion(t *testing.T) {
	set, err := Load(write(t, map[string]string{"schema.rego": schemaRego, "lib/h.rego": unusedLib, "rules.rego": rulesUsing("a if b\n\nb if a")}), "policy", "docs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := set.Eval(context.Background(), newInput(t), nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "rego_recursion_error") {
		t.Errorf("error = %v, want a rego_recursion_error", err)
	}
}
