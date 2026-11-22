// Command sofra is the Sofra assistant on the command line.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/oguzyildirim/sofra/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Getenv:   os.Getenv,
		NewModel: cli.ClaudeModel,
	})
	stop()
	os.Exit(code)
}
