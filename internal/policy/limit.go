package policy

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/topdown"
)

// TimeoutError is the error of an evaluation that LimitEval stopped.
type TimeoutError struct {
	Limit time.Duration
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("evaluating the policies took longer than %s", e.Limit)
}

// stopGrace is how long an evaluation has to stop by itself once its context
// is done.
const stopGrace = time.Second

// LimitEval limits how long all evaluations of the policy set may take
// together; 0 is no limit. Only evaluating counts: not compiling the
// policies, nor waiting for a judge between two evaluations.
func (s *Set) LimitEval(d time.Duration) {
	s.limit, s.left = d, d
}

// limited runs one evaluation, which prints to printTo, in what is left of
// the limit, if there is one.
//
// OPA looks at the context between the steps of an evaluation, but few
// built-in functions do, and a single call can take forever. An evaluation
// stuck in one is abandoned: it goes on until the process ends, but prints
// nothing more.
func (s *Set) limited(ctx context.Context, printTo io.Writer, eval func(context.Context, io.Writer) (*ast.Term, error)) (*ast.Term, error) {
	if s.limit == 0 {
		return eval(ctx, printTo)
	}
	timeout := &TimeoutError{Limit: s.limit}
	if s.left <= 0 {
		return nil, timeout
	}
	start := time.Now()
	defer func() { s.left -= time.Since(start) }()
	ctx, cancel := context.WithTimeoutCause(ctx, s.left, timeout)
	defer cancel()

	type result struct {
		term *ast.Term
		err  error
	}
	done := make(chan result, 1)
	out := &closableWriter{w: printTo}
	go func() {
		t, err := eval(ctx, out)
		done <- result{t, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		select {
		case r = <-done:
		case <-time.After(stopGrace):
			out.close()
			return nil, context.Cause(ctx)
		}
	}
	// IsCancel, since not every error of a canceled evaluation wraps that of
	// the context
	if cause := context.Cause(ctx); cause != nil && topdown.IsCancel(r.err) {
		return nil, cause
	}
	return r.term, r.err
}

// closableWriter writes to w until it is closed, and then drops what it gets.
type closableWriter struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func (c *closableWriter) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return len(p), nil
	}
	return c.w.Write(p)
}

func (c *closableWriter) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}
