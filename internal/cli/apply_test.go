// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUnknownApplyFlagFallsBack(t *testing.T) {
	args := []string{"apply", "-future-terraform-flag=true"}
	if got := unsupportedApplyFlag(args, 0); got != args[1] {
		t.Fatalf("unsupported flag = %q, want %q", got, args[1])
	}
	if got := unsupportedApplyFlag([]string{"apply", "-var", "name=value", "-parallelism=4"}, 0); got != "" {
		t.Fatalf("known flag marked unsupported: %q", got)
	}
}

func TestApplyExecutionArgsRoutesOnlyApplyFlags(t *testing.T) {
	args := []string{"apply", "-var=environment=dev", "-lock=false", "-parallelism", "4", "-target=terraform_data.example"}
	want := []string{"-lock=false", "-parallelism", "4"}
	if got := applyExecutionArgs(args, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("execution args = %#v, want %#v", got, want)
	}
}

func TestSavedPlanArgument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.tfplan")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := savedPlanArgument([]string{"apply", path}, 0); got != path {
		t.Fatalf("saved plan = %q, want %q", got, path)
	}
}

func TestSavedPlanArgumentRespectsChdir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "release.tfplan")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := savedPlanArgument([]string{"-chdir=" + dir, "apply", "release.tfplan"}, 1); got != "release.tfplan" {
		t.Fatalf("saved plan = %q, want relative argument", got)
	}
}

func TestPreparePlanCreatesManagedArtifact(t *testing.T) {
	prepared, err := preparePlan([]string{"plan", "-lock=false"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	path := prepared.path
	if prepared.retained {
		t.Fatal("managed plan unexpectedly retained")
	}
	prepared.cleanup()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("temporary plan directory still exists: %v", err)
	}
}
