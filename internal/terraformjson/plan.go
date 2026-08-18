// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"encoding/json"
	"fmt"
	"io"
)

type Plan struct {
	FormatVersion    string                    `json:"format_version"`
	TerraformVersion string                    `json:"terraform_version"`
	Applyable        bool                      `json:"applyable"`
	Complete         *bool                     `json:"complete,omitempty"`
	Errored          bool                      `json:"errored"`
	PlannedValues    PlannedValues             `json:"planned_values"`
	ResourceChanges  []ResourceChange          `json:"resource_changes"`
	ResourceDrift    []ResourceChange          `json:"resource_drift,omitempty"`
	OutputChanges    map[string]DetailedChange `json:"output_changes,omitempty"`
	DeferredChanges  []DeferredResourceChange  `json:"deferred_changes,omitempty"`
}

type DeferredResourceChange struct {
	Reason         string          `json:"reason,omitempty"`
	ResourceChange *ResourceChange `json:"resource_change,omitempty"`
}

type PlannedValues struct {
	Outputs map[string]OutputValue `json:"outputs,omitempty"`
}

type OutputValue struct {
	Sensitive bool `json:"sensitive"`
	Type      any  `json:"type,omitempty"`
	Value     any  `json:"value"`
}

type ResourceChange struct {
	Address         string         `json:"address"`
	PreviousAddress string         `json:"previous_address,omitempty"`
	ModuleAddress   string         `json:"module_address,omitempty"`
	Mode            string         `json:"mode"`
	Type            string         `json:"type"`
	Name            string         `json:"name"`
	Index           any            `json:"index,omitempty"`
	Change          DetailedChange `json:"change"`
	ActionReason    string         `json:"action_reason,omitempty"`
}

type Importing struct {
	ID       string `json:"id,omitempty"`
	Unknown  bool   `json:"unknown,omitempty"`
	Identity any    `json:"identity,omitempty"`
}

type DetailedChange struct {
	Actions         []string   `json:"actions"`
	Before          any        `json:"before"`
	After           any        `json:"after"`
	AfterUnknown    any        `json:"after_unknown"`
	BeforeSensitive any        `json:"before_sensitive"`
	AfterSensitive  any        `json:"after_sensitive"`
	ReplacePaths    []any      `json:"replace_paths,omitempty"`
	Importing       *Importing `json:"importing,omitempty"`
	GeneratedConfig string     `json:"generated_config,omitempty"`
}

func ReadPlan(r io.Reader) (Plan, error) {
	decoder := json.NewDecoder(r)
	decoder.UseNumber()
	var plan Plan
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("decode plan JSON: %w", err)
	}
	return plan, nil
}

func (change ResourceChange) Action() string {
	actions := change.Change.Actions
	switch {
	case containsAction(actions, "delete") && containsAction(actions, "create"):
		return "replace"
	case len(actions) == 1:
		switch actions[0] {
		case "delete":
			return "delete"
		case "create", "update", "read", "no-op", "forget":
			return actions[0]
		}
	}
	return "unknown"
}

func (change ResourceChange) Operation() string {
	if change.Change.Importing != nil {
		return "import"
	}
	if change.PreviousAddress != "" {
		return "move"
	}
	return change.Action()
}

func containsAction(actions []string, want string) bool {
	for _, action := range actions {
		if action == want {
			return true
		}
	}
	return false
}
