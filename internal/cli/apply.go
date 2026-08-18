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
	"path/filepath"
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

func savedPlanArgument(args []string, commandIndex int) string {
	if len(args) <= commandIndex+1 {
		return ""
	}
	candidate := args[len(args)-1]
	if strings.HasPrefix(candidate, "-") {
		return ""
	}
	statPath := candidate
	if !filepath.IsAbs(statPath) {
		for _, global := range args[:commandIndex] {
			if strings.HasPrefix(global, "-chdir=") {
				statPath = filepath.Join(strings.TrimPrefix(global, "-chdir="), statPath)
				break
			}
		}
	}
	info, err := os.Stat(statPath)
	if err != nil || info.IsDir() {
		return ""
	}
	return candidate
}

func reviewExistingPlan(opts options, plan terraformjson.Plan, stdin io.Reader, stdout io.Writer) (string, error) {
	model := tfui.NewPlanModel(opts.icons, opts.icons == "nerd" && !opts.iconsVerified)
	model.ConfigureReview(interactiveIO(stdin, stdout), true)
	model.LoadPlan(plan)
	program := tea.NewProgram(model, tea.WithOutput(stdout), tea.WithInput(stdin))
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
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = os.Environ()
	var engineStderr bytes.Buffer
	cmd.Stderr = &engineStderr
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read %s apply output: %w", opts.engine, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s apply: %w", opts.engine, err)
	}

	model := tfui.NewApplyModel(opts.icons, plan)
	interactive := interactiveIO(stdin, stdout)
	model.ConfigureInteractive(interactive)
	programOptions := []tea.ProgramOption{tea.WithOutput(stdout), tea.WithInput(nil)}
	if interactive {
		_, _ = io.WriteString(stdout, "\x1b[2J\x1b[H")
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
		if decodeErr != nil && waitErr == nil {
			waitErr = decodeErr
		}
		program.Send(tfui.ApplyFinishedMsg{Err: waitErr, ExitCode: commandExitCode(waitErr)})
		result <- waitErr
	}()
	if _, err := program.Run(); err != nil {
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
		return &ExitError{Code: exitErr.ExitCode()}
	}
	return runErr
}

func unsupportedApplyFlag(args []string, commandIndex int) string {
	flagsWithValues := map[string]bool{
		"-var": true, "-var-file": true, "-replace": true, "-target": true,
		"-lock-timeout": true, "-parallelism": true, "-state": true, "-input": true,
		"-refresh": true, "-invoke": true, "-policies": true,
	}
	knownPrefixes := []string{
		"-auto-approve", "-compact-warnings", "-destroy", "-refresh-only", "-refresh=",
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
