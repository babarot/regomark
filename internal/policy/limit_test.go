package policy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
)

func wantTimeout(t *testing.T, err error, limit time.Duration) {
	t.Helper()
	if e, ok := errors.AsType[*TimeoutError](err); !ok || e.Limit != limit {
		t.Errorf("err = %v, want a TimeoutError of %s", err, limit)
	}
}

func TestLimitEval(t *testing.T) {
	const limit = 200 * time.Millisecond
	for name, cond := range map[string]string{
		"loop": "some i in numbers.range(1, 100000); some j in numbers.range(1, 100000); i * j < 0",
		// Its error does not wrap that of the context
		"built-in function": `count(net.cidr_expand("10.0.0.0/8")) < 0`,
	} {
		t.Run(name, func(t *testing.T) {
			set := load(t, map[string]string{"schema.rego": schemaRego, "deny.rego": fmt.Sprintf(`package docs

deny contains {"rule": "A", "path": "docs/a.md", "line": 1, "message": "m"} if { %s }
`, cond)})
			set.LimitEval(limit)
			_, err := set.Eval(context.Background(), newInput(t), nil, io.Discard)
			wantTimeout(t, err, limit)

			set = load(t, map[string]string{"schema.rego": schemaRego, "ask.rego": fmt.Sprintf(`package docs

deny := set()

questions contains {"id": "q", "path": d.path, "line": 1, "blocks": d.blocks, "ask": "?"} if {
	some d in input.documents
	%s
}
`, cond)})
			set.LimitEval(limit)
			_, err = set.Questions(context.Background(), newInput(t))
			wantTimeout(t, err, limit)
		})
	}
}

// The limit is for all evaluations together, and an interruption is not taken
// for it.
func TestLimited(t *testing.T) {
	const limit = time.Hour
	set := &Set{}
	set.LimitEval(limit)
	short := func(context.Context, io.Writer) (*ast.Term, error) {
		time.Sleep(time.Millisecond)
		return ast.BooleanTerm(true), nil
	}
	if v, err := set.limited(context.Background(), io.Discard, short); v == nil || err != nil {
		t.Fatalf("got %v, %v", v, err)
	}
	if set.left > limit-time.Millisecond {
		t.Errorf("left = %s of %s", set.left, limit)
	}

	ctx, cancel := context.WithCancel(context.Background())
	_, err := set.limited(ctx, io.Discard, func(ctx context.Context, _ io.Writer) (*ast.Term, error) {
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}

	set.left = 0
	_, err = set.limited(context.Background(), io.Discard, func(context.Context, io.Writer) (*ast.Term, error) {
		t.Error("evaluated with nothing left of the limit")
		return nil, nil
	})
	wantTimeout(t, err, limit)
}

// An evaluation that does not stop is abandoned, and cannot print any more.
func TestLimitedAbandons(t *testing.T) {
	abandon := func(t *testing.T, ctx context.Context, limit time.Duration) error {
		t.Helper()
		set := &Set{}
		set.LimitEval(limit)
		release, ended := make(chan struct{}), make(chan struct{})
		var out bytes.Buffer
		_, err := set.limited(ctx, &out, func(_ context.Context, printTo io.Writer) (*ast.Term, error) {
			defer close(ended)
			fmt.Fprint(printTo, "before")
			<-release
			fmt.Fprint(printTo, "after")
			return ast.BooleanTerm(true), nil
		})
		close(release)
		<-ended
		if out.String() != "before" {
			t.Errorf("printed %q", out.String())
		}
		return err
	}
	t.Run("at the limit", func(t *testing.T) {
		const limit = 50 * time.Millisecond
		wantTimeout(t, abandon(t, context.Background(), limit), limit)
	})
	t.Run("interrupted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		if err := abandon(t, ctx, time.Hour); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})
}
