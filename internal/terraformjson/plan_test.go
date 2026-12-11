// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"strings"
	"testing"
)

func TestReadPlanAndRedactedDiff(t *testing.T) {
	input := `{
      "format_version":"1.2",
      "applyable":true,
      "resource_changes":[{
        "address":"terraform_data.example",
        "mode":"managed",
        "type":"terraform_data",
        "name":"example",
        "change":{
          "actions":["update"],
		  "before":{"input":"old","secret":"ultrasecret1","id":"known"},
		  "after":{"input":"new","secret":"ultrasecret2","id":null},
          "after_unknown":{"id":true},
          "before_sensitive":{"secret":true},
          "after_sensitive":{"secret":true}
        }
      }]
    }`
	plan, err := ReadPlan(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	change := plan.ResourceChanges[0]
	if change.Action() != "update" {
		t.Fatalf("action = %q", change.Action())
	}
	lines := Diff(change)
	joined := ""
	for _, line := range lines {
		joined += line.Path + " " + line.Before + " " + line.After + "\n"
	}
	for _, expected := range []string{"input \"old\" \"new\"", "id \"known\" (known after apply)", "secret (sensitive value) (sensitive value)"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("diff missing %q:\n%s", expected, joined)
		}
	}
	if strings.Contains(joined, "ultrasecret1") || strings.Contains(joined, "ultrasecret2") {
		t.Fatalf("sensitive value leaked:\n%s", joined)
	}
}

func TestReplacementAction(t *testing.T) {
	change := ResourceChange{Change: DetailedChange{Actions: []string{"delete", "create"}}}
	if change.Action() != "replace" {
		t.Fatalf("action = %q", change.Action())
	}
}

func TestReadPlanIncludesResourceDrift(t *testing.T) {
	input := `{
	  "format_version":"1.2",
	  "resource_drift":[{
	    "address":"aws_instance.web",
	    "mode":"managed",
	    "type":"aws_instance",
	    "name":"web",
	    "change":{"actions":["update"],"before":{"size":"small"},"after":{"size":"large"}}
	  }]
	}`
	plan, err := ReadPlan(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.ResourceDrift) != 1 || plan.ResourceDrift[0].Action() != "update" {
		t.Fatalf("resource drift was not decoded: %#v", plan.ResourceDrift)
	}
}

func TestPlanOperationsIncludeMoveImportAndForget(t *testing.T) {
	input := `{
	  "resource_changes":[
	    {"address":"terraform_data.new","previous_address":"terraform_data.old","action_reason":"replace_by_request","change":{"actions":["no-op"]}},
	    {"address":"terraform_data.imported","change":{"actions":["no-op"],"importing":{"id":"external-123"}}},
	    {"address":"terraform_data.forgotten","change":{"actions":["forget"]}}
	  ]
	}`
	plan, err := ReadPlan(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"move", "import", "forget"}
	for index, operation := range want {
		if got := plan.ResourceChanges[index].Operation(); got != operation {
			t.Fatalf("operation %d = %q, want %q", index, got, operation)
		}
	}
	if got := plan.ResourceChanges[0].ActionReason; got != "replace_by_request" {
		t.Fatalf("top-level action reason = %q", got)
	}
	if got := plan.ResourceChanges[1].Change.Importing.ID; got != "external-123" {
		t.Fatalf("import ID = %q", got)
	}
}

func TestReadPlanIncludesOutputsAndDeferredChanges(t *testing.T) {
	input := `{
	  "complete":false,
	  "output_changes":{"endpoint":{"actions":["update"],"before":"old","after":"new"}},
	  "deferred_changes":[{"reason":"instance_count_unknown","resource_change":{"address":"terraform_data.later","change":{"actions":["create"]}}}]
	}`
	plan, err := ReadPlan(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Complete == nil || *plan.Complete || len(plan.OutputChanges) != 1 || len(plan.DeferredChanges) != 1 {
		t.Fatalf("plan completion metadata was not decoded: %#v", plan)
	}
}

func TestReadPlanIncludesActionsAndChecks(t *testing.T) {
	input := `{
	  "applyable":true,
	  "action_invocations":[{
	    "address":"action.aws_lambda_invoke.deploy",
	    "type":"aws_lambda_invoke",
	    "name":"deploy",
	    "config_values":{"payload":"must-not-render"},
	    "config_sensitive":{"payload":true},
	    "lifecycle_action_trigger":{"triggering_resource_address":"aws_lambda_function.app","action_trigger_event":"after_update"}
	  }],
	  "checks":[{
	    "address":{"kind":"resource","to_display":"aws_instance.web"},
	    "status":"fail",
	    "instances":[{
	      "address":{"to_display":"aws_instance.web[0]"},
	      "status":"fail",
	      "problems":[{"message":"Server must have a public IPv6 address."}]
	    }]
	  }]
	}`
	plan, err := ReadPlan(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.ActionInvocations) != 1 || plan.ActionInvocations[0].LifecycleActionTrigger == nil {
		t.Fatalf("action invocation was not decoded: %#v", plan.ActionInvocations)
	}
	if len(plan.Checks) != 1 || len(plan.Checks[0].Instances) != 1 || plan.Checks[0].Instances[0].Problems[0].Message == "" {
		t.Fatalf("check results were not decoded: %#v", plan.Checks)
	}
}

func TestPlanWithoutApplyableFieldIsApplyableUnlessErrored(t *testing.T) {
	tests := []struct {
		json string
		want bool
	}{
		{json: `{"format_version":"1.2","resource_changes":[]}`, want: true},
		{json: `{"format_version":"1.2","errored":true}`, want: false},
		{json: `{"format_version":"1.2","applyable":false}`, want: false},
		{json: `{"format_version":"1.2","applyable":true}`, want: true},
	}
	for _, test := range tests {
		plan, err := ReadPlan(strings.NewReader(test.json))
		if err != nil {
			t.Fatal(err)
		}
		if plan.Applyable != test.want {
			t.Errorf("%s: applyable = %v, want %v", test.json, plan.Applyable, test.want)
		}
	}
}
