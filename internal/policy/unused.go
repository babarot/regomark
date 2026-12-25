package policy

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
)

// declarationRules are what the policy set declares about itself. regomark
// reads them, as it does collectedRules.
var declarationRules = []string{"schema_version", "rule_ids"}

// checkUnusedRules reports every rule outside lib/ that no rule refers to and
// that regomark does not read either: deny misspelled as dney, whose
// violations nothing would collect. When only an unused rule uses another,
// just the first is reported, since the second is in use once the name of the
// first is right. OPA refuses rules that use each other in a circle.
//
// It must never refuse a policy that is right, so what cannot be told apart
// counts as used: rules are told apart by the first name of their heads only
// (a.x and a.y are both a), and it does not matter whether the rule that
// refers to one is in use itself.
//
// If the modules do not compile, the evaluation reports it, as with
// checkDataRefs.
func checkUnusedRules(mods []module, entrypoint string) error {
	pkg, err := ast.ParseRef("data." + entrypoint)
	if err != nil {
		return fmt.Errorf("entrypoint %q: %w", entrypoint, err)
	}
	compiled := make(map[string]*ast.Module, len(mods))
	for _, m := range mods {
		compiled[m.rel] = m.m.Copy()
	}
	// The compiler drops the print calls by default, and with them the only
	// use of a rule made for a print call. checkDataRefs lets it, so that a
	// reference to nothing in a print call is no error
	c := ast.NewCompiler().WithCapabilities(capabilities()).WithEnablePrintStatements(true)
	c.Compile(compiled)
	if c.Failed() {
		return nil
	}

	used := map[string]bool{}
	all := false
	for _, m := range c.Modules {
		for _, r := range m.Rules {
			ast.WalkRefs(r, func(ref ast.Ref) bool {
				if !ref.HasPrefix(ast.DefaultRootRef) {
					return false
				}
				ref = stringPrefix(ref.ConstantPrefix())
				switch {
				case pkg.HasPrefix(ref):
					// The whole package, or a variable in place of the
					// name (data.docs[x]): it may use any rule
					all = true
				case ref.HasPrefix(pkg):
					if name, ok := ref[len(pkg)].Value.(ast.String); ok {
						used[string(name)] = true
					}
				}
				return false
			})
		}
	}
	if all {
		return nil
	}

	var errs []error
	for _, m := range mods {
		if strings.HasPrefix(m.rel, "lib/") {
			// A library may offer more than the policies use
			continue
		}
		for _, r := range m.m.Rules {
			ref := r.Head.Ref()
			if len(ref) == 0 {
				continue
			}
			v, ok := ref[0].Value.(ast.Var)
			name := string(v)
			if !ok || used[name] || slices.Contains(collectedRules, name) || slices.Contains(declarationRules, name) {
				continue
			}
			errs = append(errs, fmt.Errorf("%s:%d: no rule uses %s, and regomark collects only deny, warn and questions; a rule for the tests belongs in a _test.rego file", r.Location.File, r.Location.Row, name))
		}
	}
	return errors.Join(errs...)
}
