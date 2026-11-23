// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Command is one external program invocation.
type Command struct {
	Name  string   `json:"name"`
	Args  []string `json:"args"`
	Dir   string   `json:"dir,omitempty"`
	Env   []string `json:"env,omitempty"` // complete environment when non-nil
	Stdin []byte   `json:"-"`
}

// String renders the command for logs.
func (c Command) String() string { return strings.Join(append([]string{c.Name}, c.Args...), " ") }

// Result is the observed outcome. ExitCode is -1 when the program could not
// be started.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Err      error
}

// OK reports a zero exit with no start error.
func (r Result) OK() bool { return r.Err == nil && r.ExitCode == 0 }

// Runner executes commands; tests substitute a stub.
type Runner interface {
	Run(ctx context.Context, c Command) Result
}

// OSRunner runs real processes.
type OSRunner struct{}

// Run implements Runner.
func (OSRunner) Run(ctx context.Context, c Command) Result {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	if c.Env != nil {
		cmd.Env = c.Env
	} else {
		cmd.Env = os.Environ()
	}
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
	default:
		res.ExitCode, res.Err = -1, err
	}
	return res
}
