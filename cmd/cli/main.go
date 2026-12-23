// Command cli is the developer command line client, built as "nanaki" (SPEC §16).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/jkratz55/nanaki/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // Whoever interrupts it twice does not want to wait.
	os.Exit(cli.Run(ctx, os.Args[1:], cli.InTerminal()))
}
