// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

func TestPlanSummaryUsesDenseRowsAndActionLegend(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{
		{Address: "aws_instance.replaced", Change: terraformjson.DetailedChange{Actions: []string{"delete", "create"}}},
		{Address: "aws_instance.updated", Change: terraformjson.DetailedChange{Actions: []string{"update"}}},
	}}})
	view := model.View()
	for _, expected := range []string{"Key", "+/- REPLACE", "~ UPDATE"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("summary legend missing %q:\n%s", expected, view)
		}
	}
	first := strings.Index(view, "aws_instance.replaced")
	second := strings.Index(view, "aws_instance.updated")
	if first < 0 || second < 0 || strings.Count(view[first:second], "\n") != 1 {
		t.Fatalf("resource rows are not contiguous:\n%s", view)
	}
	if strings.Contains(view[first:second], "REPLACE") {
		t.Fatalf("resource row repeats its action label:\n%s", view)
	}
}

func TestPlanFilterSupportsActionStatusAndName(t *testing.T) {
	changes := []terraformjson.Change{
		{Resource: terraformjson.Resource{Address: "aws_lambda_function.worker", Type: "aws_lambda_function"}, Action: "update"},
		{Resource: terraformjson.Resource{Address: "aws_s3_bucket.logs", Type: "aws_s3_bucket"}, Action: "delete"},
		{Resource: terraformjson.Resource{Address: "aws_lambda_function.api", Type: "aws_lambda_function"}, Action: "replace"},
	}
	tests := []struct {
		query string
		want  []string
	}{
		{query: "destroy", want: []string{"aws_s3_bucket.logs"}},
		{query: "status:replace", want: []string{"aws_lambda_function.api"}},
		{query: "action:update lambda", want: []string{"aws_lambda_function.worker"}},
	}
	for _, test := range tests {
		var got []string
		for _, change := range changes {
			if matchesChangeFilter(change, test.query) {
				got = append(got, change.Resource.Address)
			}
		}
		if strings.Join(got, ",") != strings.Join(test.want, ",") {
			t.Errorf("filter %q = %v, want %v", test.query, got, test.want)
		}
	}
}

func TestDeleteActionIsPresentedAsDestroy(t *testing.T) {
	model := NewPlanModel("ascii")
	change := terraformjson.Change{Resource: terraformjson.Resource{Address: "aws_s3_bucket.logs"}, Action: "delete"}
	if got := model.renderChange(change); !strings.Contains(got, "DESTROY") || strings.Contains(got, "DELETE") {
		t.Fatalf("delete action has inconsistent user-facing label: %q", got)
	}
}

func TestFilterStatusCheckboxesAreKeyboardSelectable(t *testing.T) {
	model := NewPlanModel("ascii")
	model.width = 80
	model.changes = []terraformjson.Change{
		{Resource: terraformjson.Resource{Address: "aws_instance.created"}, Action: "create"},
		{Resource: terraformjson.Resource{Address: "aws_instance.updated"}, Action: "update"},
	}
	model.done = true
	model.interactive = true

	opened, _ := model.handleKey(key("/"))
	filtering := opened.(PlanModel)
	focused, _ := filtering.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	status := focused.(PlanModel)
	moved, _ := status.handleKey(tea.KeyMsg{Type: tea.KeyRight})
	status = moved.(PlanModel)
	toggled, _ := status.handleKey(key(" "))
	status = toggled.(PlanModel)

	changes := status.filteredChanges()
	if len(changes) != 1 || changes[0].Action != "update" {
		t.Fatalf("selected update checkbox returned %#v", changes)
	}
	view := status.View()
	for _, expected := range []string{"[x] update", "[ ] destroy", "space toggle"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("status picker missing %q:\n%s", expected, view)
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

func TestDiagnosticOrderingIsStableAcrossRedraws(t *testing.T) {
	model := NewPlanModel("ascii")
	for _, detail := range []string{
		"range_key is deprecated. Use key_schema instead.",
		"hash_key is deprecated. Use key_schema instead.",
	} {
		model.consume(terraformjson.Event{Type: "diagnostic", Diagnostic: &terraformjson.Diagnostic{
			Severity: "warning",
			Summary:  "Argument is deprecated",
			Detail:   detail,
		}})
	}
	model.done = true
	want := model.View()
	if strings.Index(want, "hash_key") > strings.Index(want, "range_key") {
		t.Fatalf("diagnostics are not sorted by detail:\n%s", want)
	}
	for redraw := 0; redraw < 20; redraw++ {
		if got := model.View(); got != want {
			t.Fatalf("diagnostic order changed on redraw %d:\n%s", redraw, got)
		}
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

func TestExpandedDiffUsesContiguousAttributeRows(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address: "terraform_data.example",
		Change: terraformjson.DetailedChange{
			Actions: []string{"update"},
			Before:  map[string]any{"first": "old", "second": "old"},
			After:   map[string]any{"first": "new", "second": "new"},
		},
	}}}})
	updated, _ := model.handleKey(key("enter"))
	view := updated.(PlanModel).View()
	first := strings.Index(view, "first")
	second := strings.Index(view, "second")
	if first < 0 || second < 0 || strings.Count(view[first:second], "\n") != 1 {
		t.Fatalf("attribute rows are not contiguous:\n%s", view)
	}
}

func TestExpandedDiffConstrainsAndScrollsLongValues(t *testing.T) {
	model := NewPlanModel("ascii")
	model.width = 64
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address: "terraform_data.example",
		Change: terraformjson.DetailedChange{
			Actions: []string{"update"},
			Before:  map[string]any{"image_uri": "beginning-of-a-very-long-image-reference-before"},
			After:   map[string]any{"image_uri": "beginning-of-a-very-long-image-reference-after"},
		},
	}}}})
	expanded, _ := model.handleKey(key("enter"))
	initial := expanded.(PlanModel)
	view := initial.View()
	for _, line := range strings.Split(view, "\n") {
		if lipgloss.Width(line) > model.width {
			t.Fatalf("detail line exceeds terminal width (%d > %d): %q", lipgloss.Width(line), model.width, line)
		}
	}
	if !strings.Contains(view, "←/→ values") || !strings.Contains(view, "…") {
		t.Fatalf("long value does not advertise horizontal scrolling:\n%s", view)
	}
	scrolledModel, _ := initial.handleKey(tea.KeyMsg{Type: tea.KeyRight})
	scrolled := scrolledModel.(PlanModel)
	if scrolled.detailHorizontal != 1 || scrolled.View() == view {
		t.Fatal("right arrow did not scroll long values")
	}
}

func TestPlanSeparatesDriftFromIntendedChanges(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		ResourceDrift: []terraformjson.ResourceChange{{
			Address: "aws_instance.drifted", Type: "aws_instance", Name: "drifted",
			Change: terraformjson.DetailedChange{Actions: []string{"update"}, Before: map[string]any{"size": "small"}, After: map[string]any{"size": "large"}},
		}},
		ResourceChanges: []terraformjson.ResourceChange{{
			Address: "aws_instance.planned", Type: "aws_instance", Name: "planned",
			Change: terraformjson.DetailedChange{Actions: []string{"create"}, After: map[string]any{"size": "small"}},
		}},
	}})

	view := model.View()
	driftHeading := strings.Index(view, "Observed drift")
	plannedHeading := strings.Index(view, "Planned changes")
	if driftHeading < 0 || plannedHeading < 0 || driftHeading > plannedHeading {
		t.Fatalf("drift and intended changes were not separated:\n%s", view)
	}
	if !strings.Contains(view, "1 resource changed outside configuration") {
		t.Fatalf("drift summary missing:\n%s", view)
	}

	expanded, _ := model.handleKey(key("enter"))
	detail := expanded.(PlanModel).View()
	for _, expected := range []string{"aws_instance.drifted", "size", `"small"`, `"large"`} {
		if !strings.Contains(detail, expected) {
			t.Fatalf("drift detail missing %q:\n%s", expected, detail)
		}
	}
}

func TestDriftOnlyPlanCannotBeApplied(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		ResourceDrift: []terraformjson.ResourceChange{{
			Address: "aws_instance.drifted", Type: "aws_instance", Name: "drifted",
			Change: terraformjson.DetailedChange{Actions: []string{"update"}},
		}},
	}})
	updated, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if updated.(PlanModel).Decision() == "apply" || cmd != nil {
		t.Fatal("drift-only plan was applyable")
	}
	if view := model.View(); !strings.Contains(view, "enter inspect") {
		t.Fatalf("drift-only review is not interactive:\n%s", view)
	}
}

func TestPlanRendersMoveImportAndForgetOperations(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{
		{Address: "terraform_data.new", PreviousAddress: "terraform_data.old", Change: terraformjson.DetailedChange{Actions: []string{"no-op"}}},
		{Address: "terraform_data.imported", Change: terraformjson.DetailedChange{Actions: []string{"no-op"}, Importing: &terraformjson.Importing{ID: "external-123"}}},
		{Address: "terraform_data.forgotten", Change: terraformjson.DetailedChange{Actions: []string{"forget"}}},
	}}})
	view := model.View()
	for _, expected := range []string{"MOVE", "terraform_data.new", "IMPORT", "terraform_data.imported", "FORGET", "terraform_data.forgotten", "1 move", "1 import", "1 forget"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("operation summary missing %q:\n%s", expected, view)
		}
	}

	selected, _ := model.handleKey(key("j"))
	updated, _ := selected.(PlanModel).handleKey(key("enter"))
	if detail := updated.(PlanModel).View(); !strings.Contains(detail, "moved from terraform_data.old") {
		t.Fatalf("move detail missing previous address:\n%s", detail)
	}
}

func TestOutputOnlyPlanIsVisibleAndApplyable(t *testing.T) {
	model := NewPlanModel("ascii")
	model.width = 100
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		OutputChanges: map[string]terraformjson.DetailedChange{
			"endpoint": {Actions: []string{"update"}, Before: "https://old.example", After: "https://new.example"},
			"token":    {Actions: []string{"update"}, Before: "secret-before", After: "secret-after", BeforeSensitive: true, AfterSensitive: true},
		},
	}})
	view := model.View()
	for _, expected := range []string{"Output changes", "endpoint", "https://old.example", "https://new.example", "token", "(sensitive value)", "ctrl+a apply"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("output-only plan missing %q:\n%s", expected, view)
		}
	}
	for _, secret := range []string{"secret-before", "secret-after"} {
		if strings.Contains(view, secret) {
			t.Fatalf("sensitive output leaked %q:\n%s", secret, view)
		}
	}
	approved, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if approved.(PlanModel).Decision() != "" || cmd == nil || !strings.Contains(approved.(PlanModel).View(), "Approval received") {
		t.Fatal("output-only plan could not be approved")
	}
	started, quit := approved.(PlanModel).Update(cmd())
	if started.(PlanModel).Decision() != "apply" || quit == nil {
		t.Fatal("output-only plan did not start after acknowledgement")
	}
}

func TestIncompletePlanExplainsDeferredWork(t *testing.T) {
	complete := false
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Complete: &complete,
		DeferredChanges: []terraformjson.DeferredResourceChange{{
			Reason:         "instance_count_unknown",
			ResourceChange: &terraformjson.ResourceChange{Address: "terraform_data.later"},
		}},
	}})
	view := model.View()
	for _, expected := range []string{"Plan is incomplete", "1 change deferred", "Another plan/apply round", "terraform_data.later", "instance count unknown"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("incomplete plan missing %q:\n%s", expected, view)
		}
	}
}

func TestActionOnlyPlanIsVisibleApplyableAndSensitiveSafe(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		ActionInvocations: []terraformjson.ActionInvocation{{
			Address:         "action.aws_lambda_invoke.deploy",
			ConfigValues:    map[string]any{"payload": "must-not-render"},
			ConfigSensitive: map[string]any{"payload": true},
			LifecycleActionTrigger: &terraformjson.LifecycleActionTrigger{
				TriggeringResourceAddress: "aws_lambda_function.app",
				ActionTriggerEvent:        "after_update",
			},
		}},
	}})
	view := model.View()
	for _, expected := range []string{"Actions (1)", "INVOKE", "action.aws_lambda_invoke.deploy", "triggered by aws_lambda_function.app on after update", "ctrl+a apply"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("action-only plan missing %q:\n%s", expected, view)
		}
	}
	if strings.Contains(view, "must-not-render") {
		t.Fatalf("sensitive action configuration leaked:\n%s", view)
	}
	approved, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if approved.(PlanModel).Decision() != "" || cmd == nil || !strings.Contains(approved.(PlanModel).View(), "Approval received") {
		t.Fatal("action-only plan could not be approved")
	}
}

func TestPlanRendersCheckFailuresAndProblems(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{Checks: []terraformjson.CheckResult{{
		Address: terraformjson.CheckAddress{Kind: "resource", ToDisplay: "aws_instance.web"},
		Status:  "fail",
		Instances: []terraformjson.CheckResultInstance{{
			Address:  terraformjson.CheckAddress{ToDisplay: "aws_instance.web[0]"},
			Status:   "fail",
			Problems: []terraformjson.CheckProblem{{Message: "Server must have a public IPv6 address."}},
		}},
	}}}})
	view := model.View()
	for _, expected := range []string{"No immediate resource changes", "Checks (1)", "1 failed", "FAIL", "aws_instance.web[0]", "Server must have a public IPv6 address."} {
		if !strings.Contains(view, expected) {
			t.Fatalf("check result missing %q:\n%s", expected, view)
		}
	}
	if strings.Contains(view, "Infrastructure is up to date") {
		t.Fatalf("failed check was presented as converged:\n%s", view)
	}
}

func TestReplacementExplainsReasonAndForcingAttributes(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, false)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{ResourceChanges: []terraformjson.ResourceChange{{
		Address:      "aws_instance.web",
		ActionReason: "replace_because_cannot_update",
		Change: terraformjson.DetailedChange{
			Actions:      []string{"delete", "create"},
			Before:       map[string]any{"network": map[string]any{"subnet": "old"}},
			After:        map[string]any{"network": map[string]any{"subnet": "new"}},
			ReplacePaths: []any{[]any{"network", "subnet"}},
		},
	}}}})
	updated, _ := model.handleKey(key("enter"))
	view := updated.(PlanModel).View()
	for _, expected := range []string{"replacement required by changed attributes", "forces replacement: network.subnet"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("replacement context missing %q:\n%s", expected, view)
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
	if decision := approved.(PlanModel).Decision(); decision != "" || cmd == nil {
		t.Fatalf("ctrl+a did not acknowledge apply: decision=%q cmd=%v", decision, cmd)
	}
	if view := approved.(PlanModel).View(); !strings.Contains(view, "Approval received") || !strings.Contains(view, "Starting apply") {
		t.Fatalf("apply acknowledgement was not visible:\n%s", view)
	}
	started, quit := approved.(PlanModel).Update(cmd())
	if decision := started.(PlanModel).Decision(); decision != "apply" || quit == nil {
		t.Fatalf("acknowledged apply did not start: decision=%q cmd=%v", decision, quit)
	}
}

func TestDestructivePlanRequiresSecondControlA(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable: true,
		ResourceChanges: []terraformjson.ResourceChange{
			{Address: "terraform_data.replaced", Change: terraformjson.DetailedChange{Actions: []string{"delete", "create"}}},
			{Address: "terraform_data.destroyed", Change: terraformjson.DetailedChange{Actions: []string{"delete"}}},
		},
	}})

	confirming, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	confirmation := confirming.(PlanModel)
	if confirmation.Decision() != "" || cmd != nil {
		t.Fatalf("destructive plan applied without confirmation: decision=%q cmd=%v", confirmation.Decision(), cmd)
	}
	for _, expected := range []string{"!!  DESTRUCTIVE APPLY", "THIS PLAN WILL:", "1 resource replaced", "1 resource destroyed", "Ctrl+A again", "esc back"} {
		if view := confirmation.View(); !strings.Contains(view, expected) {
			t.Fatalf("confirmation missing %q:\n%s", expected, view)
		}
	}

	approved, cmd := confirmation.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	if cmd == nil || !strings.Contains(approved.(PlanModel).View(), "Approval received") {
		t.Fatal("second ctrl+a did not acknowledge destructive apply")
	}
	started, quit := approved.(PlanModel).Update(cmd())
	if started.(PlanModel).Decision() != "apply" || quit == nil {
		t.Fatal("confirmed destructive apply did not start")
	}
}

func TestDestructiveConfirmationCanReturnToReview(t *testing.T) {
	model := NewPlanModel("ascii")
	model.ConfigureReview(true, true)
	model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
		Applyable:       true,
		ResourceChanges: []terraformjson.ResourceChange{{Address: "terraform_data.destroyed", Change: terraformjson.DetailedChange{Actions: []string{"delete"}}}},
	}})
	confirming, _ := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
	returned, cmd := confirming.(PlanModel).handleKey(key("esc"))
	if cmd != nil || returned.(PlanModel).Decision() != "" || strings.Contains(returned.(PlanModel).View(), "DESTRUCTIVE APPLY") {
		t.Fatal("escape did not return to plan review")
	}
}

func TestDestructiveConfirmationUsesProgressiveAlertIcon(t *testing.T) {
	for _, test := range []struct {
		mode string
		icon string
	}{
		{mode: "nerd", icon: "🚨"},
		{mode: "unicode", icon: "🚨"},
		{mode: "ascii", icon: "!!"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			model := NewPlanModel(test.mode)
			model.ConfigureReview(true, true)
			model.ready(PlanReadyMsg{Plan: terraformjson.Plan{
				Applyable:       true,
				ResourceChanges: []terraformjson.ResourceChange{{Address: "terraform_data.destroyed", Change: terraformjson.DetailedChange{Actions: []string{"delete"}}}},
			}})
			confirming, _ := model.handleKey(tea.KeyMsg{Type: tea.KeyCtrlA})
			if view := confirming.(PlanModel).View(); !strings.Contains(view, test.icon+"  DESTRUCTIVE APPLY") {
				t.Fatalf("confirmation does not use %s alert icon:\n%s", test.mode, view)
			}
		})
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
	for _, expected := range []string{"Apply complete", "Outputs (2)", "base_url", "https://example.test", "(sensitive)"} {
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
