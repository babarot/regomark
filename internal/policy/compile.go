package policy

import (
	"encoding/json"
	"errors"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/babarot/regomark/internal/input"
)

// compileOptions are what the compiles of a policy set differ in. A run
// compiles it once for each combination, since they do not give the same
// results:
//
//   - with the schema, a policy set written for another version of the input
//     fails to type-check, before anything can tell that its version differs;
//   - with the print calls, what is in them counts: an error in one stops the
//     evaluation, and a rule that only one uses is in use.
type compileOptions struct {
	inputSchema bool // type-check the references to the input against its schema
	print       bool // keep the print calls, which are dropped otherwise
}

// compile compiles copies of the modules, since the compiler rewrites what it
// gets. The errors, if any, are in the compiler; compileError reports them.
func compile(modules []*ast.Module, opts compileOptions) *ast.Compiler {
	c := ast.NewCompiler().WithCapabilities(capabilities()).WithEnablePrintStatements(opts.print)
	if opts.inputSchema {
		c = c.WithSchemas(inputSchema())
	}
	copies := make(map[string]*ast.Module, len(modules))
	for _, m := range modules {
		copies[m.Package.Location.File] = m.Copy()
	}
	c.Compile(copies)
	return c
}

// compileError returns the errors of the compiler, one on each line, or nil.
func compileError(c *ast.Compiler) error {
	var errs []error
	for _, err := range c.Errors {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// inputSchema returns the schema of the input for the type checker. It does
// not check the input itself, which input.Validate does.
func inputSchema() *ast.SchemaSet {
	var schema any
	if err := json.Unmarshal(input.Schema(), &schema); err != nil {
		panic(err) // input.Schema has just made it
	}
	schemas := ast.NewSchemaSet()
	schemas.Put(ast.SchemaRootRef, schema)
	return schemas
}
