// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tf/internal/terraformjson"
)

func TestPlanModelCollapsesSuccessfulRefreshes(t *testing.T) {
	model := NewPlanModel("ascii")
	resource := terraformjson.Resource{Address: "aws_instance.web"}
	model.consume(terraformjson.Event{Type: "refresh_start", Hook: &terraformjson.Hook{Resource: resource}})
	model.consume(terraformjson.Event{Type: "refresh_complete", Hook: &terraformjson.Hook{Resource: resource}})
	model.done = true

	view := model.View()
	if !strings.Contains(view, "1 resources checked · no changes") {
		t.Fatalf("missing collapsed refresh summary:\n%s", view)
	}
	if strings.Contains(view, "aws_instance.web") {
		t.Fatalf("successful refresh leaked into permanent output:\n%s", view)
	}
}

func TestPlanModelSortsChangesByRisk(t *testing.T) {
	model := NewPlanModel("ascii")
	for _, change := range []terraformjson.Change{
		{Resource: terraformjson.Resource{Address: "aws_instance.created"}, Action: "create"},
		{Resource: terraformjson.Resource{Address: "aws_instance.updated"}, Action: "update"},
		{Resource: terraformjson.Resource{Address: "aws_instance.destroyed"}, Action: "delete"},
		{Resource: terraformjson.Resource{Address: "aws_instance.replaced"}, Action: "replace"},
	} {
		model.consume(terraformjson.Event{Type: "planned_change", Change: &change})
	}
	model.done = true

	view := model.View()
	positions := []int{
		strings.Index(view, "aws_instance.replaced"),
		strings.Index(view, "aws_instance.destroyed"),
		strings.Index(view, "aws_instance.updated"),
		strings.Index(view, "aws_instance.created"),
	}
	for index, position := range positions {
		if position < 0 {
			t.Fatalf("change %d missing:\n%s", index, view)
		}
		if index > 0 && position < positions[index-1] {
			t.Fatalf("changes are not risk sorted:\n%s", view)
		}
	}
}

func TestPlanModelGroupsDuplicateDiagnostics(t *testing.T) {
	model := NewPlanModel("ascii")
	diagnostic := terraformjson.Diagnostic{Severity: "warning", Summary: "Argument is deprecated", Detail: "Use key_schema instead."}
	model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &diagnostic})
	model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &diagnostic})
	model.done = true

	view := model.View()
	if !strings.Contains(view, "2 warnings · 1 unique issues") || !strings.Contains(view, "×2") {
		t.Fatalf("diagnostics were not grouped:\n%s", view)
	}
}

func TestPlanModelLabelsErrors(t *testing.T) {
	model := NewPlanModel("ascii")
	diagnostic := terraformjson.Diagnostic{Severity: "error", Summary: "No valid credential sources found"}
	model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &diagnostic})
	model.done = true
	model.err = &fakeError{}
	model.exitCode = 1

	view := model.View()
	if !strings.Contains(view, "1 error · 1 unique issues") || strings.Contains(view, "0 warnings") {
		t.Fatalf("error diagnostics were mislabeled:\n%s", view)
	}
}

func TestPlanModelAddsActionableDiagnosticContext(t *testing.T) {
	model := NewPlanModel("ascii")
	for _, address := range []string{"aws_dynamodb_table.accounts", "aws_dynamodb_table.messages"} {
		diagnostic := terraformjson.Diagnostic{
			Severity: "warning",
			Summary:  "Argument is deprecated",
			Detail:   "hash_key is deprecated. Use key_schema instead.",
			Address:  address,
			Range:    &terraformjson.SourceRange{Filename: "accounts.tf", Start: terraformjson.SourcePosition{Line: 1}},
		}
		model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &diagnostic})
	}
	model.done = true

	view := model.View()
	if !strings.Contains(view, "aws_dynamodb_table · 2 resources · accounts.tf:1") {
		t.Fatalf("diagnostic context is not actionable:\n%s", view)
	}
}

func TestPlanModelHintsWhenNerdFontIsUnverified(t *testing.T) {
	model := NewPlanModel("nerd", true)
	model.done = true
	if view := model.View(); !strings.Contains(view, "run `tf icons`") {
		t.Fatalf("missing Nerd Font verification hint:\n%s", view)
	}
}

func TestPlanReviewExpandsDetailedDiff(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		ResourceChanges: []terraformjson.ResourceChange{{
			Address: "terraform_data.example", Type: "terraform_data", Name: "example",
			Change: terraformjson.DetailedChange{
				Actions: []string{"update"},
				Before:  map[string]any{"input": "old"},
				After:   map[string]any{"input": "new"},
			},
		}},
	}})
	updated, _ := model.handleKey(key("enter"))
	view := updated.(PlanModel).View()
	for _, expected := range []string{"terraform_data.example", "input", "\"old\"", "\"new\""} {
		if !strings.Contains(view, expected) {
			t.Fatalf("expanded diff missing %q:\n%s", expected, view)
		}
	}
}

func TestPlanCanBeCancelledWhileRunning(t *testing.T) {
	model := NewPlanModel("ascii")
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	result := updated.(PlanModel)
	if result.Decision() != "interrupt" || cmd == nil {
		t.Fatalf("running plan did not request cancellation: decision=%q cmd=%v", result.Decision(), cmd)
	}
}

func TestAutoApprovedPlanChoosesApply(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true, true)
	updated, cmd := model.Update(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable:       true,
		ResourceChanges: []terraformjson.ResourceChange{{Address: "terraform_data.example", Change: terraformjson.DetailedChange{Actions: []string{"create"}}}},
	}})
	result := updated.(PlanModel)
	if result.Decision() != "apply" || cmd == nil {
		t.Fatalf("auto-approved plan decision=%q cmd=%v", result.Decision(), cmd)
	}
}

func TestApplyRequiresControlA(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable:       true,
		ResourceChanges: []terraformjson.ResourceChange{{Address: "terraform_data.example", Change: terraformjson.DetailedChange{Actions: []string{"create"}}}},
	}})

	plain, _ := model.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if decision := plain.(PlanModel).Decision(); decision != "" {
		t.Fatalf("plain a unexpectedly approved apply: %q", decision)
	}
	approved, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if decision := approved.(PlanModel).Decision(); decision != "apply" || cmd == nil {
		t.Fatalf("ctrl+a did not approve apply: decision=%q cmd=%v", decision, cmd)
	}
}

func TestRefreshResourcesUseCompactRows(t *testing.T) {
	model := NewPlanModel("ascii")
	model.active["terraform_data.first"] = activeResource{address: "terraform_data.first", started: time.Now().Add(-2 * time.Second)}
	model.active["terraform_data.second"] = activeResource{address: "terraform_data.second", started: time.Now().Add(-time.Second)}
	view := model.progressView()
	first := strings.Index(view, "terraform_data.first")
	second := strings.Index(view, "terraform_data.second")
	if first < 0 || second < 0 || second <= first {
		t.Fatalf("active resources missing or misordered:\n%s", view)
	}
	if lines := strings.Count(view[first:second], "\n"); lines != 1 {
		t.Fatalf("active resource rows contain %d line breaks, want 1:\n%s", lines, view)
	}
}

func TestRefreshExplainsRecentlyStartedResources(t *testing.T) {
	model := NewPlanModel("ascii")
	model.active["terraform_data.recent"] = activeResource{address: "terraform_data.recent", started: time.Now()}
	view := model.progressView()
	for _, expected := range []string{"1 active (0 long-running)", "1 active operation started recently"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("refresh output missing %q:\n%s", expected, view)
		}
	}
}

func TestNoChangeApplyRendersOutputsWithoutReviewFooter(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{PlannedValues: terraformjson.PlannedValues{Outputs: map[string]terraformjson.OutputValue{
		"base_url": {Value: "https://example.test"},
		"token":    {Sensitive: true, Value: "must-not-leak"},
	}}}})
	view := model.View()
	for _, expected := range []string{"Apply complete", "Outputs  2", "base_url", "https://example.test", "(sensitive)"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("no-change apply missing %q:\n%s", expected, view)
		}
	}
	for _, forbidden := range []string{"must-not-leak", "apply unavailable", "↑/↓ navigate"} {
		if strings.Contains(view, forbidden) {
			t.Fatalf("no-change apply contains %q:\n%s", forbidden, view)
		}
	}
}

func key(value string) tea.KeyMsg {
	if value == "enter" {
		return tea.KeyMsg{Type: tea.KeyEnter}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(value)}
}

type fakeError struct{}

func (*fakeError) Error() string { return "failed" }
