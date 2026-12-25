package policy

import (
	"errors"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/util"

	"github.com/babarot/regomark/internal/input"
)

// Input is an input as the policies see it, converted once for all the
// evaluations of a run.
type Input struct {
	documents []input.Document
	value     ast.Object
}

// NewInput converts in, which must have passed input.Validate, as nothing
// here checks its documents and files again. Its judgments must be empty:
// Eval takes them apart. in must not change while the Input is in use, except
// for its judgments.
func NewInput(in *input.Input) (*Input, error) {
	if len(in.Judgments) > 0 {
		return nil, errors.New("the input to evaluate must have no judgments; they are passed apart")
	}
	v, err := toValue(in)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(ast.Object)
	if !ok {
		return nil, errors.New("the input to evaluate is not an object")
	}
	return &Input{documents: in.Documents, value: obj}, nil
}

// withJudgments returns the input with the judgments, one or more, in place
// of its empty ones. It shares the rest with in, whose value stays as it is.
func (in *Input) withJudgments(judgments []input.Judgment) (ast.Object, error) {
	// Only the judgments are new. No constraint of the schema spans the
	// fields of the input, so they can be validated without the rest
	if err := input.Validate(&input.Input{
		SchemaVersion: input.SchemaVersion, Root: ".",
		Documents: []input.Document{}, Files: []input.File{}, Judgments: judgments,
	}); err != nil {
		return nil, err
	}
	v, err := toValue(judgments)
	if err != nil {
		return nil, err
	}
	key := ast.StringTerm("judgments")
	with := ast.NewObject([2]*ast.Term{key, ast.NewTerm(v)})
	in.value.Foreach(func(k, v *ast.Term) {
		if !k.Equal(key) {
			with.Insert(k, v)
		}
	})
	return with, nil
}

// toValue converts x as OPA converts an input that it is given as a Go value.
func toValue(x any) (ast.Value, error) {
	if err := util.RoundTripFast(&x); err != nil {
		return nil, err
	}
	return ast.InterfaceToValue(x)
}
