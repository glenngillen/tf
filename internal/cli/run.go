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
		return enhancedPlan(ctx, opts, engineArgs, planIndex, stdin, stdout, stderr, false, false)
	}
	if applyIndex := commandIndex(engineArgs, "apply"); applyIndex >= 0 && shouldEnhance(opts.ui, stdout) && !hasJSONFlag(engineArgs[applyIndex+1:]) {
		if unsupported := unsupportedApplyFlag(engineArgs, applyIndex); unsupported != "" {
			fmt.Fprintf(stderr, "tf: %s is not yet classified for enhanced apply; using the native engine UI\n", unsupported)
			return proxy(ctx, opts.engine, engineArgs, stdin, stdout, stderr)
		}
		return enhancedApply(ctx, opts, engineArgs, applyIndex, stdin, stdout, stderr)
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

func enhancedPlan(ctx context.Context, opts options, args []string, planIndex int, stdin io.Reader, stdout, stderr io.Writer, applyMode, autoApply bool) error {
	planCtx, cancelPlan := context.WithCancel(ctx)
	defer cancelPlan()
	path, err := exec.LookPath(opts.engine)
	if err != nil {
		return fmt.Errorf("find engine %q: %w", opts.engine, err)
	}

	prepared, err := preparePlan(args, planIndex)
	if err != nil {
		return err
	}
	defer prepared.cleanup()
	cmd := exec.CommandContext(planCtx, path, prepared.args...)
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
	interactive := interactiveIO(stdin, stdout)
	model.ConfigureReview(interactive, applyMode, autoApply)
	programOptions := []tea.ProgramOption{tea.WithOutput(stdout), tea.WithInput(nil)}
	if interactive {
		programOptions = []tea.ProgramOption{tea.WithOutput(stdout), tea.WithInput(stdin)}
	}
	program := tea.NewProgram(model, programOptions...)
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
		returnErr := finalErr
		var plan terraformjson.Plan
		if finalErr == nil || exitCode == 2 {
			plan, finalErr = readSavedPlan(planCtx, opts.engine, args, planIndex, prepared.path)
			if finalErr != nil {
				exitCode = 1
				returnErr = finalErr
			}
		}
		program.Send(tfui.PlanReadyMsg{Plan: plan, Err: finalErr, ExitCode: exitCode})
		result <- returnErr
	}()

	finalModel, err := program.Run()
	if err != nil {
		return fmt.Errorf("render plan: %w", err)
	}
	interruptedByUser := false
	if review, ok := finalModel.(tfui.PlanModel); ok && review.Decision() == "interrupt" {
		interruptedByUser = true
		if !review.Done() {
			cancelPlan()
		}
	}
	runErr := <-result
	if interruptedByUser {
		return &ExitError{Code: 130}
	}
	if applyMode && (runErr == nil || commandExitCode(runErr) == 2) {
		review, ok := finalModel.(tfui.PlanModel)
		if ok && review.Decision() == "apply" {
			return enhancedApplySavedPlan(ctx, opts, args, planIndex, prepared.path, stdin, stdout, stderr)
		}
		return nil
	}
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
	if errors.Is(ctx.Err(), context.Canceled) {
		if runtime.GOOS == "windows" {
			return &ExitError{Code: 1}
		}
		return &ExitError{Code: 130}
	}
	var engineErr *exec.ExitError
	if errors.As(err, &engineErr) {
		return &ExitError{Code: engineErr.ExitCode()}
	}
	return fmt.Errorf("run %q: %w", engine, err)
}
