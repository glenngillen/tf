// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"tf/internal/terraformjson"
)

func TestGlobalApplyFailureNeverShowsSuccessFooter(t *testing.T) {
	model := NewApplyModel("ascii", terraformjson.Plan{})
	updated, _ := model.Update(ApplyFinishedMsg{Err: errors.New("exit status 1"), ExitCode: 1})
	view := updated.(ApplyModel).View()
	if strings.Contains(view, "completed successfully") {
		t.Fatalf("failed apply shows success footer:\n%s", view)
	}
	if !strings.Contains(view, "engine exited with status 1") {
		t.Fatalf("failed apply does not report engine status:\n%s", view)
	}
}

func TestApplyForwardsEveryControlC(t *testing.T) {
	model := NewApplyModel("ascii", terraformjson.Plan{})
	model.ConfigureInteractive(true)
	forwarded := 0
	model.ConfigureInterrupt(func() { forwarded++ })
	var current tea.Model = model
	for range 2 {
		var cmd tea.Cmd
		current, cmd = current.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatal("Ctrl+C during apply was swallowed")
		}
		cmd()
	}
	if forwarded != 2 {
		t.Fatalf("forwarded %d interrupts, want 2", forwarded)
	}
	if view := current.(ApplyModel).View(); !strings.Contains(view, "Interrupt sent to the engine") {
		t.Fatalf("interrupt not acknowledged:\n%s", view)
	}
	// An interrupted engine's result is returned without an extra review step.
	_, cmd := current.Update(ApplyFinishedMsg{Err: errors.New("exit status 1"), ExitCode: 1})
	if cmd == nil {
		t.Fatal("interrupted apply waited for review instead of returning")
	}
}

func TestMovedOrImportedDestroyIsNotHidden(t *testing.T) {
	moved := terraformjson.ResourceChange{PreviousAddress: "old.addr", Change: terraformjson.DetailedChange{Actions: []string{"delete", "create"}}}
	if got := moved.Operation(); got != "replace" {
		t.Fatalf("moved replacement labelled %q", got)
	}
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{Applyable: true, ResourceChanges: []terraformjson.ResourceChange{
		{Address: "terraform_data.moved", PreviousAddress: "terraform_data.old", Change: terraformjson.DetailedChange{Actions: []string{"delete"}}},
	}}})
	confirming, _ := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if !strings.Contains(confirming.(PlanModel).View(), "DESTRUCTIVE APPLY") {
		t.Fatal("moved destroy skipped destructive confirmation")
	}
}

func TestUnfamiliarActionsAreShown(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{
		{Address: "terraform_data.future", Change: terraformjson.DetailedChange{Actions: []string{"future-op"}}},
	}}})
	if view := model.View(); !strings.Contains(view, "terraform_data.future") || !strings.Contains(view, "1 unfamiliar") {
		t.Fatalf("unfamiliar action hidden:\n%s", view)
	}
}
