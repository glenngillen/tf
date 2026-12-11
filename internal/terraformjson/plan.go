// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

type Plan struct {
	FormatVersion     string                    `json:"format_version"`
	TerraformVersion  string                    `json:"terraform_version"`
	Applyable         bool                      `json:"applyable"`
	Complete          *bool                     `json:"complete,omitempty"`
	Errored           bool                      `json:"errored"`
	PlannedValues     PlannedValues             `json:"planned_values"`
	ResourceChanges   []ResourceChange          `json:"resource_changes"`
	ResourceDrift     []ResourceChange          `json:"resource_drift,omitempty"`
	OutputChanges     map[string]DetailedChange `json:"output_changes,omitempty"`
	DeferredChanges   []DeferredResourceChange  `json:"deferred_changes,omitempty"`
	Checks            []CheckResult             `json:"checks,omitempty"`
	ActionInvocations []ActionInvocation        `json:"action_invocations,omitempty"`
}

type DeferredResourceChange struct {
	Reason         string          `json:"reason,omitempty"`
	ResourceChange *ResourceChange `json:"resource_change,omitempty"`
}

type ActionInvocation struct {
	Address                string                  `json:"address,omitempty"`
	Type                   string                  `json:"type,omitempty"`
	Name                   string                  `json:"name,omitempty"`
	ProviderName           string                  `json:"provider_name,omitempty"`
	ConfigValues           any                     `json:"config_values,omitempty"`
	ConfigSensitive        any                     `json:"config_sensitive,omitempty"`
	ConfigUnknown          any                     `json:"config_unknown,omitempty"`
	LifecycleActionTrigger *LifecycleActionTrigger `json:"lifecycle_action_trigger,omitempty"`
	InvokeActionTrigger    *InvokeActionTrigger    `json:"invoke_action_trigger,omitempty"`
}

type LifecycleActionTrigger struct {
	TriggeringResourceAddress string `json:"triggering_resource_address,omitempty"`
	ActionTriggerEvent        string `json:"action_trigger_event,omitempty"`
	ActionTriggerBlockIndex   int    `json:"action_trigger_block_index"`
	ActionsListIndex          int    `json:"actions_list_index"`
}

type InvokeActionTrigger struct{}

type CheckResult struct {
	Address   CheckAddress          `json:"address"`
	Status    string                `json:"status"`
	Instances []CheckResultInstance `json:"instances,omitempty"`
}

type CheckAddress struct {
	Kind        string `json:"kind,omitempty"`
	ToDisplay   string `json:"to_display,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Module      string `json:"module,omitempty"`
	InstanceKey any    `json:"instance_key,omitempty"`
}

type CheckResultInstance struct {
	Address  CheckAddress   `json:"address"`
	Status   string         `json:"status"`
	Problems []CheckProblem `json:"problems,omitempty"`
}

type CheckProblem struct {
	Message string `json:"message"`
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
	data, err := io.ReadAll(r)
	if err != nil {
		return Plan{}, fmt.Errorf("read plan JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var plan Plan
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("decode plan JSON: %w", err)
	}
	// "applyable" only exists in newer Terraform releases; OpenTofu and older
	// Terraform omit it. A saved plan those engines produce is applyable
	// unless it errored, so infer that instead of refusing every apply.
	var probe struct {
		Applyable *bool `json:"applyable"`
	}
	if err := json.Unmarshal(data, &probe); err == nil && probe.Applyable == nil {
		plan.Applyable = !plan.Errored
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

// Operation is the label shown for a change. Import and move labels are only
// used when the underlying action is non-destructive, so a moved or imported
// resource that will be destroyed or replaced is never hidden behind them.
func (change ResourceChange) Operation() string {
	if action := change.Action(); action == "replace" || action == "delete" || action == "unknown" {
		return action
	}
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
