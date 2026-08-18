// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"strings"
	"testing"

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

type fakeError struct{}

func (*fakeError) Error() string { return "failed" }
