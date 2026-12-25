package judge

import "errors"

// How much of what a command prints is kept.
const (
	maxOutput = 1 << 20 // of standard output, where an answer is far smaller
	maxStderr = 4 << 10 // of the end of standard error, which an error quotes
)

var errTooLong = errors.New("the output is longer than 1 MiB")

// limitedBuffer keeps what is written, up to limit bytes. The write that goes
// past them fails, which closes the command's output, and calls exceeded.
type limitedBuffer struct {
	b        []byte
	limit    int
	over     bool
	exceeded func()
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if len(w.b)+len(p) > w.limit {
		w.over = true
		w.exceeded()
		return 0, errTooLong
	}
	w.b = append(w.b, p...)
	return len(p), nil
}

// tailBuffer keeps the last limit bytes of what is written.
type tailBuffer struct {
	b     []byte
	limit int
}

func (w *tailBuffer) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	if n := len(w.b) - w.limit; n > 0 {
		w.b = append(w.b[:0], w.b[n:]...)
	}
	return len(p), nil
}
