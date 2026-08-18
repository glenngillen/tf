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
