// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"tf/internal/terraformjson"
)

type preparedPlan struct {
	args     []string
	path     string
	cleanup  func()
	retained bool
}

func preparePlan(args []string, planIndex int) (preparedPlan, error) {
	prepared := preparedPlan{args: append([]string(nil), args...), cleanup: func() {}}
	prepared.args = insertArgs(prepared.args, planIndex+1, "-json")

	for index := planIndex + 1; index < len(prepared.args); index++ {
		arg := prepared.args[index]
		switch {
		case strings.HasPrefix(arg, "-out="):
			prepared.path = strings.TrimPrefix(arg, "-out=")
			prepared.retained = true
			return prepared, nil
		case arg == "-out" && index+1 < len(prepared.args):
			prepared.path = prepared.args[index+1]
			prepared.retained = true
			return prepared, nil
		}
	}

	dir, err := os.MkdirTemp("", "tf-plan-*")
	if err != nil {
		return preparedPlan{}, fmt.Errorf("create temporary plan directory: %w", err)
	}
	prepared.path = dir + string(os.PathSeparator) + "plan.tfplan"
	prepared.args = insertArgs(prepared.args, planIndex+1, "-out="+prepared.path)
	prepared.cleanup = func() { _ = os.RemoveAll(dir) }
	return prepared, nil
}

func readSavedPlan(ctx context.Context, engine string, originalArgs []string, commandIndex int, planPath string) (terraformjson.Plan, error) {
	path, err := exec.LookPath(engine)
	if err != nil {
		return terraformjson.Plan{}, fmt.Errorf("find engine %q: %w", engine, err)
	}
	args := append([]string(nil), originalArgs[:commandIndex]...)
	args = append(args, "show", "-json", planPath)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = os.Environ()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return terraformjson.Plan{}, fmt.Errorf("read saved plan: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return terraformjson.Plan{}, fmt.Errorf("inspect saved plan: %w", err)
	}
	plan, decodeErr := terraformjson.ReadPlan(stdout)
	waitErr := cmd.Wait()
	if decodeErr != nil {
		return terraformjson.Plan{}, decodeErr
	}
	if waitErr != nil {
		return terraformjson.Plan{}, fmt.Errorf("inspect saved plan: %w", waitErr)
	}
	return plan, nil
}

func insertArgs(args []string, index int, values ...string) []string {
	result := make([]string, 0, len(args)+len(values))
	result = append(result, args[:index]...)
	result = append(result, values...)
	result = append(result, args[index:]...)
	return result
}
