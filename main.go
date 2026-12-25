// regomark checks Markdown documents with rego policies.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/babarot/regomark/internal/cli"
)

// grace is how long an interrupted run has to end by itself. The judge's
// commands are killed at once; what can take longer is work that does not
// watch the context, or a write to an output nobody reads.
const grace = 2 * time.Second

func main() {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "regomark:", err)
		os.Exit(cli.ExitError)
	}
	signals := []os.Signal{syscall.SIGTERM}
	// Asking for a signal ends its being ignored, as SIGINT is in a command
	// that a shell script runs in the background
	if !signal.Ignored(os.Interrupt) {
		signals = append(signals, os.Interrupt)
	}
	// Never stopped, which would cancel ctx too: the process ends with Run
	ctx, _ := signal.NotifyContext(context.Background(), signals...)
	context.AfterFunc(ctx, func() {
		time.Sleep(grace)
		os.Exit(cli.ExitInterrupted)
	})
	os.Exit(cli.Run(ctx, os.Args[1:], dir, os.Stdout, os.Stderr))
}
