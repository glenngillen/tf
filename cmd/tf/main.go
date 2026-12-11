// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"tf/internal/cli"
)

func main() {
	// SIGTERM is forwarded to a running engine (see cli.engineCommand) and tf
	// waits for the engine to exit before returning its result.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()

	// A terminal Ctrl+C reaches the engine directly through the foreground
	// process group, so tf must not die or kill the engine; it waits for the
	// engine's own graceful shutdown. With no engine running, Ctrl+C exits.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	go func() {
		for range interrupts {
			if !cli.EngineActive() {
				os.Exit(130)
			}
		}
	}()

	if err := cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		var exitErr *cli.ExitError
		if cli.AsExitError(err, &exitErr) {
			os.Exit(exitErr.Code)
		}
		fmt.Fprintln(os.Stderr, "tf:", err)
		os.Exit(1)
	}
}
