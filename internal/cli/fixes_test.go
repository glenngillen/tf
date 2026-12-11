// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"tf/internal/terraformjson"
)

func TestSubcommandIgnoresArgumentValuesNamedLikeCommands(t *testing.T) {
	tests := []struct {
		args       []string
		plan, appl int
	}{
		{args: []string{"plan"}, plan: 0, appl: -1},
		{args: []string{"-chdir=infra", "apply", "-auto-approve"}, plan: -1, appl: 1},
		{args: []string{"state", "show", "plan"}, plan: -1, appl: -1},
		{args: []string{"apply", "plan"}, plan: -1, appl: 0},
		{args: []string{"workspace", "select", "apply"}, plan: -1, appl: -1},
		{args: []string{"-help"}, plan: -1, appl: -1},
	}
	for _, test := range tests {
		sub := subcommandIndex(test.args)
		if got := commandIndex(test.args, sub, "plan"); got != test.plan {
			t.Errorf("%v: plan index = %d, want %d", test.args, got, test.plan)
		}
		if got := commandIndex(test.args, sub, "apply"); got != test.appl {
			t.Errorf("%v: apply index = %d, want %d", test.args, got, test.appl)
		}
	}
}

func TestSavedPlanArgumentIgnoresOptionValues(t *testing.T) {
	dir := t.TempDir()
	varFile := filepath.Join(dir, "variables.tfvars")
	if err := os.WriteFile(varFile, []byte("x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		args []string
		want string
	}{
		{args: []string{"apply", "-var-file", varFile}, want: ""},
		{args: []string{"apply", "-var-file=" + varFile}, want: ""},
		{args: []string{"apply", "-target", "aws_instance.web", "-parallelism", "4"}, want: ""},
		{args: []string{"apply", "-var-file", varFile, "missing.tfplan"}, want: "missing.tfplan"},
		{args: []string{"apply", "-input=false", "release.tfplan"}, want: "release.tfplan"},
		{args: []string{"-chdir=infra", "apply", "release.tfplan"}, want: "release.tfplan"},
	}
	for _, test := range tests {
		index := subcommandIndex(test.args)
		if got := savedPlanArgument(test.args, index); got != test.want {
			t.Errorf("%v: saved plan = %q, want %q", test.args, got, test.want)
		}
	}
}

func writeFakeEngine(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-engine")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSavedPlanInspectionKeepsEngineDiagnostics(t *testing.T) {
	engine := writeFakeEngine(t, "echo 'Error: Failed to read the given file as a state or plan file' >&2\nexit 1\n")
	_, err := readSavedPlan(context.Background(), engine, []string{"apply", "broken.tfplan"}, 0, "broken.tfplan")
	if err == nil {
		t.Fatal("inspection of a broken plan succeeded")
	}
	for _, want := range []string{"inspect saved plan broken.tfplan", "status 1", "Failed to read the given file"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q is missing %q", err, want)
		}
	}
}

func TestTFVersionDoesNotNeedAnEngine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TF_ENGINE", "tf-test-missing-engine")
	var stdout bytes.Buffer
	if err := Run(context.Background(), []string{"--tf-version"}, nil, &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stdout.String(), "tf dev") {
		t.Fatalf("--tf-version output = %q", stdout.String())
	}
	if err := Run(context.Background(), []string{"--tf-version", "plan"}, nil, &stdout, &bytes.Buffer{}); err == nil {
		t.Fatal("--tf-version with arguments was accepted")
	}
}

func TestEngineVersionStillPassesThrough(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	engine := writeFakeEngine(t, "echo \"engine: $*\"\n")
	var stdout bytes.Buffer
	if err := Run(context.Background(), []string{"--engine=" + engine, "--ui=raw", "version"}, nil, &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "engine: version\n" {
		t.Fatalf("tf version output = %q", stdout.String())
	}
}

func TestCancelledEngineIsSignalledNotKilled(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "terminated")
	engine := writeFakeEngine(t, "trap 'sleep 0.2; echo graceful > "+marker+"; exit 3' TERM\necho started\ni=0\nwhile [ $i -lt 40 ]; do sleep 0.05; i=$((i+1)); done\nexit 0\n")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := engineCommand(ctx, engine)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := startEngine(cmd); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := stdout.Read(buf); err != nil {
		t.Fatal(err)
	}
	if !EngineActive() {
		t.Fatal("running engine not tracked as active")
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- waitEngine(cmd) }()
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("engine did not exit after SIGTERM")
	}
	if errors.Is(err, syscall.EPERM) {
		t.Skip("this environment does not permit signalling child processes")
	}
	if code := commandExitCode(err); code != 3 {
		t.Fatalf("exit code = %d (%v), want the engine's own status 3", code, err)
	}
	if data, _ := os.ReadFile(marker); strings.TrimSpace(string(data)) != "graceful" {
		t.Fatal("engine was not allowed to finish its shutdown handler")
	}
	if EngineActive() {
		t.Fatal("finished engine still tracked as active")
	}
}

func TestNonInteractiveSavedPlanReviewDoesNotWaitOrApply(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	opts, _, err := parseOptions([]string{"--icons=ascii"})
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	done := make(chan string, 1)
	go func() {
		decision, _ := reviewExistingPlan(opts, terraformjson.Plan{Applyable: true, ResourceChanges: []terraformjson.ResourceChange{
			{Address: "terraform_data.example", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
		}}, strings.NewReader(""), &stdout)
		done <- decision
	}()
	select {
	case decision := <-done:
		if decision == "apply" {
			t.Fatal("non-interactive review approved the plan")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("non-interactive saved-plan review waited for input")
	}
	if !strings.Contains(stdout.String(), "terraform_data.example") {
		t.Fatalf("plan was not shown:\n%s", stdout.String())
	}
}
