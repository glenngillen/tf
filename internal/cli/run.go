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
	if opts.showVersion {
		if len(engineArgs) > 0 {
			return fmt.Errorf("--tf-version does not take arguments (use `tf version` for the engine version)")
		}
		writeWrapperVersion(stdout)
		return nil
	}
	if len(engineArgs) == 1 {
		switch engineArgs[0] {
		case "icons":
			return runIcons(opts, stdin, stdout)
		case "doctor":
			return runDoctor(opts, stdout)
		}
	}

	subcommand := subcommandIndex(engineArgs)
	if planIndex := commandIndex(engineArgs, subcommand, "plan"); planIndex >= 0 && shouldEnhance(opts.ui, stdout) && !hasJSONFlag(engineArgs[planIndex+1:]) {
		return enhancedPlan(ctx, opts, engineArgs, planIndex, stdin, stdout, stderr, false, false)
	}
	if applyIndex := commandIndex(engineArgs, subcommand, "apply"); applyIndex >= 0 && shouldEnhance(opts.ui, stdout) && !hasJSONFlag(engineArgs[applyIndex+1:]) {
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

// subcommandIndex returns the position of the engine subcommand: the first
// argument after the engine's global options (which all start with "-" and
// take their values inline, e.g. -chdir=DIR). Later arguments are operands or
// option values and never select a subcommand.
func subcommandIndex(args []string) int {
	for index, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return index
		}
	}
	return -1
}

func commandIndex(args []string, subcommand int, command string) int {
	if subcommand >= 0 && args[subcommand] == command {
		return subcommand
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
	cmd := engineCommand(planCtx, path, prepared.args...)
	cmd.Stdin = stdin
	var engineStderr bytes.Buffer
	cmd.Stderr = &engineStderr
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read %s plan output: %w", opts.engine, err)
	}
	if err := startEngine(cmd); err != nil {
		return fmt.Errorf("start %s plan: %w", opts.engine, err)
	}

	model := tfui.NewPlanModel(opts.icons, opts.icons == "nerd" && !opts.iconsVerified)
	interactive := interactiveIO(stdin, stdout)
	model.ConfigureReview(interactive, applyMode, autoApply)
	var programInput io.Reader
	if interactive {
		programInput = stdin
	}
	program := tea.NewProgram(model, programOptions(stdout, programInput)...)
	stopQuit := quitOnCancel(ctx, program)
	defer stopQuit()
	result := make(chan error, 1)
	go func() {
		decodeErr := terraformjson.Decode(stream, func(event terraformjson.Event) error {
			program.Send(tfui.EngineEventMsg(event))
			return nil
		})
		waitErr := waitEngine(cmd)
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
			// Raw terminal mode turned Ctrl+C into a key press; forward it
			// so the engine can stop gracefully, then wait for it below.
			interruptEngine(cmd)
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
		return &ExitError{Code: commandExitCode(runErr)}
	}
	return runErr
}

func proxy(ctx context.Context, engine string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	path, err := exec.LookPath(engine)
	if err != nil {
		return fmt.Errorf("find engine %q: %w", engine, err)
	}

	cmd := engineCommand(ctx, path, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err = runEngine(cmd)
	if err == nil {
		return nil
	}
	var engineErr *exec.ExitError
	if errors.As(err, &engineErr) {
		return &ExitError{Code: commandExitCode(err)}
	}
	return fmt.Errorf("run %q: %w", engine, err)
}
