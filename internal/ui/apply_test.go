// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"strings"
	"testing"

	"tf/internal/terraformjson"
)

func TestApplyModelCollapsesCompletedResources(t *testing.T) {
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
	if strings.Contains(view, "   ok terraform_data.example") {
		t.Fatalf("completed resource was not collapsed:\n%s", view)
	}
	if !strings.Contains(view, "1 resource completed successfully") {
		t.Fatalf("completion summary missing:\n%s", view)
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
	for _, expected := range []string{"Outputs  2", "endpoint", "https://example.test", "(sensitive)"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("apply output missing %q:\n%s", expected, view)
		}
	}
	if strings.Contains(view, "must-not-leak") {
		t.Fatalf("sensitive output leaked:\n%s", view)
	}
}
