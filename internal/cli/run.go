// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"tf/internal/terraformjson"
	tfui "tf/internal/ui"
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
	if len(engineArgs) == 1 {
		switch engineArgs[0] {
		case "icons":
			return runIcons(opts, stdin, stdout)
		case "doctor":
			return runDoctor(opts, stdout)
		}
	}

	if planIndex := commandIndex(engineArgs, "plan"); planIndex >= 0 && shouldEnhance(opts.ui, stdout) && !hasJSONFlag(engineArgs[planIndex+1:]) {
		return enhancedPlan(ctx, opts, engineArgs, planIndex, stdin, stdout, stderr)
	}

	return proxy(ctx, opts.engine, engineArgs, stdin, stdout, stderr)
}

func shouldEnhance(mode string, stdout io.Writer) bool {
	if mode == "raw" || mode == "plain" {
		return false
	}
	if mode == "enhanced" {
		return true
	}
	file, ok := stdout.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func commandIndex(args []string, command string) int {
	for index, arg := range args {
		if arg == command {
			return index
		}
	}
	return -1
}

func hasJSONFlag(args []string) bool {
	for _, arg := range args {
		if arg == "-json" || strings.HasPrefix(arg, "-json=") {
			return true
		}
	}
	return false
}

func enhancedPlan(ctx context.Context, opts options, args []string, planIndex int, stdin io.Reader, stdout, stderr io.Writer) error {
	path, err := exec.LookPath(opts.engine)
	if err != nil {
		return fmt.Errorf("find engine %q: %w", opts.engine, err)
	}

	enhancedArgs := append([]string(nil), args...)
	enhancedArgs = append(enhancedArgs[:planIndex+1], append([]string{"-json"}, enhancedArgs[planIndex+1:]...)...)
	cmd := exec.CommandContext(ctx, path, enhancedArgs...)
	cmd.Stdin = stdin
	cmd.Env = os.Environ()
	var engineStderr bytes.Buffer
	cmd.Stderr = &engineStderr
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read %s plan output: %w", opts.engine, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s plan: %w", opts.engine, err)
	}

	model := tfui.NewPlanModel(opts.icons, opts.icons == "nerd" && !opts.iconsVerified)
	program := tea.NewProgram(model, tea.WithOutput(stdout), tea.WithInput(nil))
	result := make(chan error, 1)
	go func() {
		decodeErr := terraformjson.Decode(stream, func(event terraformjson.Event) error {
			program.Send(tfui.EngineEventMsg(event))
			return nil
		})
		waitErr := cmd.Wait()
		exitCode := commandExitCode(waitErr)
		finalErr := waitErr
		if decodeErr != nil && waitErr == nil {
			finalErr = decodeErr
			exitCode = 1
		}
		program.Send(tfui.PlanFinishedMsg{Err: finalErr, ExitCode: exitCode})
		result <- finalErr
	}()

	if _, err := program.Run(); err != nil {
		return fmt.Errorf("render plan: %w", err)
	}
	runErr := <-result
	if runErr == nil {
		return nil
	}
	if engineStderr.Len() > 0 {
		_, _ = io.Copy(stderr, &engineStderr)
	}
	var engineErr *exec.ExitError
	if errors.As(runErr, &engineErr) {
		return &ExitError{Code: engineErr.ExitCode()}
	}
	return runErr
}

func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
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
