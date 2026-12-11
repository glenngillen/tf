// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tf/internal/terraformjson"
)

func TestApplyModelShowsCompletedResourcesWithCheck(t *testing.T) {
	plan := terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address: "terraform_data.example",
		Change:  terraformjson.DetailedChange{Actions: []string{"create"}},
	}}}
	model := NewApplyModel("ascii", plan)
	resource := terraformjson.Resource{Address: "terraform_data.example"}
	model.consume(terraformjson.Event{Type: "apply_start", Hook: &terraformjson.Hook{Resource: resource, Action: "create"}})
	model.consume(terraformjson.Event{Type: "apply_complete", Hook: &terraformjson.Hook{Resource: resource, Action: "create"}})
	model.done = true

	view := model.View()
	if !strings.Contains(view, "ok terraform_data.example") {
		t.Fatalf("completed resource does not show a check:\n%s", view)
	}
	if !strings.Contains(view, "1 resource completed successfully") {
		t.Fatalf("completion summary missing:\n%s", view)
	}
}

func TestApplyResourceRowsAreContiguous(t *testing.T) {
	plan := terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{
		{Address: "terraform_data.first", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
		{Address: "terraform_data.second", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
	}}
	model := NewApplyModel("ascii", plan)
	view := model.View()
	first := strings.Index(view, "terraform_data.first")
	second := strings.Index(view, "terraform_data.second")
	if first < 0 || second < 0 || strings.Count(view[first:second], "\n") != 1 {
		t.Fatalf("apply resource rows are not contiguous:\n%s", view)
	}
}

func TestApplyElapsedPrecisionDropsAfterTenSeconds(t *testing.T) {
	tests := []struct {
		name    string
		elapsed time.Duration
		want    string
	}{
		{name: "sub-second precision while recent", elapsed: 9*time.Second + 400*time.Millisecond, want: "9.4s"},
		{name: "whole seconds at threshold", elapsed: 10*time.Second + 400*time.Millisecond, want: "10s"},
		{name: "whole seconds after threshold", elapsed: 18*time.Second + 600*time.Millisecond, want: "19s"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatApplyElapsed(test.elapsed); got != test.want {
				t.Fatalf("formatApplyElapsed(%s) = %q, want %q", test.elapsed, got, test.want)
			}
		})
	}
}

func TestApplyResourcesKeepStablePositionsAsStateChanges(t *testing.T) {
	plan := terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{
		{Address: "terraform_data.first", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
		{Address: "terraform_data.second", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
		{Address: "terraform_data.third", Change: terraformjson.DetailedChange{Actions: []string{"create"}}},
	}}
	model := NewApplyModel("ascii", plan)
	resource := terraformjson.Resource{Address: "terraform_data.second"}
	model.consume(terraformjson.Event{Type: "apply_start", Hook: &terraformjson.Hook{Resource: resource, Action: "create"}})
	model.consume(terraformjson.Event{Type: "apply_complete", Hook: &terraformjson.Hook{Resource: resource, Action: "create", ElapsedSeconds: 2}})
	view := model.View()
	first := strings.Index(view, "terraform_data.first")
	second := strings.Index(view, "terraform_data.second")
	third := strings.Index(view, "terraform_data.third")
	if !(first < second && second < third) {
		t.Fatalf("resource moved after completion:\n%s", view)
	}
	if !strings.Contains(view[second:], "2s") {
		t.Fatalf("completed resource did not retain elapsed time:\n%s", view)
	}
}

func TestApplyResourceTimingSpansAllLifecyclePhases(t *testing.T) {
	plan := terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address: "terraform_data.example", Change: terraformjson.DetailedChange{Actions: []string{"delete", "create"}},
	}}}
	model := NewApplyModel("ascii", plan)
	resource := terraformjson.Resource{Address: "terraform_data.example"}
	model.consume(terraformjson.Event{Type: "apply_start", Hook: &terraformjson.Hook{Resource: resource, Action: "delete"}})
	entry := model.resources[resource.Address]
	entry.started = time.Now().Add(-3 * time.Second)
	model.resources[resource.Address] = entry
	model.consume(terraformjson.Event{Type: "apply_complete", Hook: &terraformjson.Hook{Resource: resource, Action: "delete", ElapsedSeconds: 1}})
	model.consume(terraformjson.Event{Type: "apply_start", Hook: &terraformjson.Hook{Resource: resource, Action: "create"}})
	model.consume(terraformjson.Event{Type: "apply_complete", Hook: &terraformjson.Hook{Resource: resource, Action: "create", ElapsedSeconds: 1}})
	if elapsed := model.resources[resource.Address].elapsed; elapsed < 3*time.Second {
		t.Fatalf("replacement timing reset between lifecycle phases: %s", elapsed)
	}
}

func TestFailedApplyRemainsInteractiveWithDiagnosticDetail(t *testing.T) {
	plan := terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address: "terraform_data.example",
		Change:  terraformjson.DetailedChange{Actions: []string{"update"}},
	}}}
	model := NewApplyModel("ascii", plan)
	model.width = 80
	model.ConfigureInteractive(true)
	resource := terraformjson.Resource{Address: "terraform_data.example"}
	model.consume(terraformjson.Event{Type: "apply_errored", Hook: &terraformjson.Hook{Resource: resource, Action: "update"}})
	model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &terraformjson.Diagnostic{
		Severity: "error",
		Summary:  "Error in function call",
		Detail:   "Call to function failed because the file does not exist. Check the configured source path.",
		Address:  "terraform_data.example",
	}})
	updated, cmd := model.Update(ApplyFinishedMsg{Err: &fakeError{}, ExitCode: 1})
	failed := updated.(ApplyModel)
	if cmd != nil {
		t.Fatal("interactive failed apply quit before the user could inspect it")
	}
	view := failed.View()
	for _, expected := range []string{"Apply failed", "x terraform_data.example", "Error in function call", "file does not exist", "enter inspect"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("failed apply missing %q:\n%s", expected, view)
		}
	}
	inspected, _ := failed.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if view := inspected.(ApplyModel).View(); !strings.Contains(view, "esc back") {
		t.Fatalf("failure detail did not open:\n%s", view)
	}
}

func TestApplyModelRendersOutputsAndRedactsSensitiveValues(t *testing.T) {
	model := NewApplyModel("ascii", terraformjson.Plan{})
	model.consume(terraformjson.Event{Type: "outputs", Outputs: map[string]terraformjson.OutputValue{
		"endpoint": {Value: "https://example.test"},
		"secret":   {Sensitive: true, Value: "must-not-leak"},
	}})
	model.done = true
	view := model.View()
	for _, expected := range []string{"Outputs (2)", "endpoint", "https://example.test", "(sensitive)"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("apply output missing %q:\n%s", expected, view)
		}
	}
	if strings.Contains(view, "must-not-leak") {
		t.Fatalf("sensitive output leaked:\n%s", view)
	}
}
