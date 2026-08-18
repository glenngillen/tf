// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
)

type ExitError struct {
	Code int
}

func (e *ExitError) Error() string { return fmt.Sprintf("engine exited with status %d", e.Code) }

func AsExitError(err error, target **ExitError) bool { return errors.As(err, target) }

func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	opts, engineArgs, err := parseOptions(args)
	if err != nil {
		return err
	}

	// The proxy is deliberately the baseline behavior. Enhanced plan/apply
	// handlers will opt in only when they can preserve the invocation safely.
	return proxy(ctx, opts.engine, engineArgs, stdin, stdout, stderr)
}

func proxy(ctx context.Context, engine string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	path, err := exec.LookPath(engine)
	if err != nil {
		return fmt.Errorf("find engine %q: %w", engine, err)
	}

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()

	err = cmd.Run()
	if err == nil {
		return nil
	}
	var engineErr *exec.ExitError
	if errors.As(err, &engineErr) {
		return &ExitError{Code: engineErr.ExitCode()}
	}
	if errors.Is(err, context.Canceled) {
		if runtime.GOOS == "windows" {
			return &ExitError{Code: 1}
		}
		return &ExitError{Code: 130}
	}
	return fmt.Errorf("run %q: %w", engine, err)
}
