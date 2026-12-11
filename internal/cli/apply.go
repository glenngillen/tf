// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"tf/internal/terraformjson"
	tfui "tf/internal/ui"
)

func enhancedApply(ctx context.Context, opts options, args []string, applyIndex int, stdin io.Reader, stdout, stderr io.Writer) error {
	if planPath := savedPlanArgument(args, applyIndex); planPath != "" {
		plan, err := readSavedPlan(ctx, opts.engine, args, applyIndex, planPath)
		if err != nil {
			return err
		}
		decision, err := reviewExistingPlan(opts, plan, stdin, stdout)
		if err != nil {
			return err
		}
		if decision == "interrupt" {
			return &ExitError{Code: 130}
		}
		if decision != "apply" {
			return nil
		}
		return enhancedApplySavedPlan(ctx, opts, args, applyIndex, planPath, stdin, stdout, stderr)
	}

	planArgs := append([]string(nil), args...)
	planArgs[applyIndex] = "plan"
	autoApprove := false
	filtered := planArgs[:applyIndex+1]
	for _, arg := range planArgs[applyIndex+1:] {
		if arg == "-auto-approve" || arg == "-auto-approve=true" {
			autoApprove = true
			continue
		}
		if arg == "-auto-approve=false" {
			continue
		}
		filtered = append(filtered, arg)
	}
	return enhancedPlan(ctx, opts, filtered, applyIndex, stdin, stdout, stderr, true, autoApprove)
}

// savedPlanArgument returns the saved-plan operand given to apply, if any.
// Option values (e.g. the file after -var-file) are never mistaken for a plan,
// and an operand is returned even if the file is missing so that apply fails
// clearly instead of silently generating a substitute plan.
func savedPlanArgument(args []string, commandIndex int) string {
	operand := ""
	for index := commandIndex + 1; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			if index+1 < len(args) {
				operand = args[index+1]
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			if applyFlagsWithValues[arg] {
				index++
			}
			continue
		}
		operand = arg
	}
	return operand
}

func reviewExistingPlan(opts options, plan terraformjson.Plan, stdin io.Reader, stdout io.Writer) (string, error) {
	model := tfui.NewPlanModel(opts.icons, opts.icons == "nerd" && !opts.iconsVerified)
	interactive := interactiveIO(stdin, stdout)
	model.ConfigureReview(interactive, true)
	model.LoadPlan(plan)
	if !interactive {
		// Nothing can approve the plan without a terminal: show it once and
		// apply nothing, rather than waiting for input that never arrives.
		_, _ = io.WriteString(stdout, model.View())
		return "", nil
	}
	program := tea.NewProgram(model, programOptions(stdout, stdin)...)
	finalModel, err := program.Run()
	if err != nil {
		return "", fmt.Errorf("review saved plan: %w", err)
	}
	review, ok := finalModel.(tfui.PlanModel)
	if !ok {
		return "", fmt.Errorf("review saved plan: unexpected UI model")
	}
	return review.Decision(), nil
}

func enhancedApplySavedPlan(ctx context.Context, opts options, originalArgs []string, commandIndex int, planPath string, stdin io.Reader, stdout, stderr io.Writer) error {
	path, err := exec.LookPath(opts.engine)
	if err != nil {
		return fmt.Errorf("find engine %q: %w", opts.engine, err)
	}
	plan, err := readSavedPlan(ctx, opts.engine, originalArgs, commandIndex, planPath)
	if err != nil {
		return err
	}
	args := append([]string(nil), originalArgs[:commandIndex]...)
	args = append(args, "apply", "-json")
	args = append(args, applyExecutionArgs(originalArgs, commandIndex)...)
	args = append(args, planPath)
	cmd := engineCommand(ctx, path, args...)
	var engineStderr bytes.Buffer
	cmd.Stderr = &engineStderr
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read %s apply output: %w", opts.engine, err)
	}
	if err := startEngine(cmd); err != nil {
		return fmt.Errorf("start %s apply: %w", opts.engine, err)
	}

	model := tfui.NewApplyModel(opts.icons, plan)
	interactive := interactiveIO(stdin, stdout)
	model.ConfigureInteractive(interactive)
	// In raw terminal mode Ctrl+C arrives as a key press; each one is
	// forwarded to the engine, which decides how to shut down.
	model.ConfigureInterrupt(func() { interruptEngine(cmd) })
	var programInput io.Reader
	if interactive {
		_, _ = io.WriteString(stdout, "\x1b[2J\x1b[H")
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
		if decodeErr != nil && waitErr == nil {
			waitErr = decodeErr
		}
		program.Send(tfui.ApplyFinishedMsg{Err: waitErr, ExitCode: commandExitCode(waitErr)})
		result <- waitErr
	}()
	if _, err := program.Run(); err != nil {
		<-result
		return fmt.Errorf("render apply: %w", err)
	}
	runErr := <-result
	if runErr == nil {
		return nil
	}
	if engineStderr.Len() > 0 {
		_, _ = io.Copy(stderr, &engineStderr)
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return &ExitError{Code: commandExitCode(runErr)}
	}
	return runErr
}

// applyFlagsWithValues are apply options whose value may be given as the next
// argument. Boolean options (-input, -refresh, -lock, ...) only take inline
// values, so the argument after them is an operand.
var applyFlagsWithValues = map[string]bool{
	"-var": true, "-var-file": true, "-replace": true, "-target": true,
	"-lock-timeout": true, "-parallelism": true, "-state": true, "-state-out": true,
	"-backup": true, "-invoke": true, "-policies": true,
}

func unsupportedApplyFlag(args []string, commandIndex int) string {
	flagsWithValues := applyFlagsWithValues
	knownPrefixes := []string{
		"-auto-approve", "-compact-warnings", "-destroy", "-refresh-only", "-refresh", "-input", "-lock",
		"-replace=", "-target=", "-var=", "-var-file=", "-input=", "-lock=",
		"-lock-timeout=", "-parallelism=", "-state=", "-invoke=", "-policies=", "-no-color",
	}
	for index := commandIndex + 1; index < len(args); index++ {
		arg := args[index]
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		if flagsWithValues[arg] {
			index++
			if index >= len(args) {
				return arg
			}
			continue
		}
		known := false
		for _, prefix := range knownPrefixes {
			if arg == prefix || (strings.HasSuffix(prefix, "=") && strings.HasPrefix(arg, prefix)) {
				known = true
				break
			}
		}
		if !known {
			return arg
		}
	}
	return ""
}

func applyExecutionArgs(args []string, commandIndex int) []string {
	var result []string
	for index := commandIndex + 1; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "-compact-warnings" || arg == "-no-color":
			result = append(result, arg)
		case strings.HasPrefix(arg, "-lock=") || strings.HasPrefix(arg, "-lock-timeout=") || strings.HasPrefix(arg, "-parallelism=") || strings.HasPrefix(arg, "-state="):
			result = append(result, arg)
		case arg == "-lock-timeout" || arg == "-parallelism" || arg == "-state":
			if index+1 < len(args) {
				result = append(result, arg, args[index+1])
				index++
			}
		}
	}
	return result
}
