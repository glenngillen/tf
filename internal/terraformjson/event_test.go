// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"strings"
	"testing"
)

func TestDecodeTerraformAndOpenTofuEvents(t *testing.T) {
	input := strings.Join([]string{
		`{"@module":"terraform.ui","type":"version","ui":"1.0"}`,
		`{"@module":"tofu.ui","type":"planned_change","change":{"resource":{"addr":"aws_instance.web"},"action":"replace"}}`,
	}, "\n")

	var events []Event
	err := Decode(strings.NewReader(input), func(event Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2", len(events))
	}
	if events[1].Change.Resource.Address != "aws_instance.web" || events[1].Change.Action != "replace" {
		t.Fatalf("unexpected change: %#v", events[1].Change)
	}
}

func TestDecodePreservesUnknownEvent(t *testing.T) {
	const input = `{"type":"future_event","new_field":true}`
	err := Decode(strings.NewReader(input), func(event Event) error {
		if event.Type != "future_event" || len(event.Raw) == 0 {
			t.Fatalf("unknown event was not preserved: %#v", event)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
