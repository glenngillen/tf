// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync/atomic"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

// activeEngines counts engine subprocesses that have started and not yet been
// reaped. While one is running, tf leaves interrupt handling to the engine.
var activeEngines atomic.Int32

// EngineActive reports whether an engine subprocess is currently running.
//
// A terminal Ctrl+C is delivered to the whole foreground process group, so a
// running engine receives it directly. tf must then stay alive (rather than
// exit or kill the engine) so it can wait for the engine to finish its own
// graceful shutdown, release state locks, clean up, and report the result.
func EngineActive() bool { return activeEngines.Load() > 0 }

// engineCommand builds an engine subprocess. Cancelling ctx (tf received
// SIGTERM) forwards SIGTERM to the engine instead of killing it, and Wait
// still waits for the engine to exit on its own terms.
func engineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = os.Environ()
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	return cmd
}

func startEngine(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	activeEngines.Add(1)
	return nil
}

func waitEngine(cmd *exec.Cmd) error {
	defer activeEngines.Add(-1)
	return cmd.Wait()
}

func runEngine(cmd *exec.Cmd) error {
	if err := startEngine(cmd); err != nil {
		return err
	}
	return waitEngine(cmd)
}

// interruptEngine forwards one interrupt to a running engine. It is used when
// the terminal is in raw mode, where Ctrl+C arrives as a key press rather than
// as a signal to the process group.
func interruptEngine(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(os.Interrupt)
	}
}

// commandExitCode returns the engine's exit status, mapping death by signal
// to the conventional 128+signal.
func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exitErr.ExitCode()
	}
	return 1
}

// quitOnCancel restores the terminal promptly when tf is asked to terminate.
// Callers still wait for the engine to exit afterwards.
func quitOnCancel(ctx context.Context, program *tea.Program) (stop func()) {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			program.Quit()
		case <-done:
		}
	}()
	return func() { close(done) }
}

// programOptions disables Bubble Tea's own SIGINT/SIGTERM handling: tf's main
// package owns signals so an interrupt can never end the UI while the engine
// is still running.
func programOptions(stdout io.Writer, stdin io.Reader) []tea.ProgramOption {
	options := []tea.ProgramOption{tea.WithOutput(stdout), tea.WithoutSignalHandler()}
	if stdin == nil {
		return append(options, tea.WithInput(nil))
	}
	return append(options, tea.WithInput(stdin))
}
