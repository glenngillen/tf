// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"tf/internal/terraformjson"
)

type ApplyFinishedMsg struct {
	Err      error
	ExitCode int
}

type applyResource struct {
	address string
	action  string
	state   string
	started time.Time
	elapsed time.Duration
}

type ApplyModel struct {
	theme       Theme
	icons       Icons
	spinner     spinner.Model
	started     time.Time
	width       int
	resources   map[string]applyResource
	diagnostics map[string]*diagnosticGroup
	done        bool
	err         error
	exitCode    int
	outputs     map[string]terraformjson.OutputValue
}

func NewApplyModel(iconMode string, plan terraformjson.Plan) ApplyModel {
	if iconMode == "auto" {
		iconMode = "unicode"
	}
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA"))
	m := ApplyModel{
		theme: DefaultTheme(), icons: IconTheme(iconMode), spinner: s, started: time.Now(),
		resources: make(map[string]applyResource), diagnostics: make(map[string]*diagnosticGroup),
	}
	for _, change := range plan.ResourceChanges {
		action := change.Action()
		if action == "no-op" || action == "unknown" {
			continue
		}
		m.resources[change.Address] = applyResource{address: change.Address, action: action, state: "pending"}
	}
	return m
}

func (m ApplyModel) Init() tea.Cmd { return m.spinner.Tick }

func (m ApplyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case spinner.TickMsg:
		if m.done {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case EngineEventMsg:
		m.consume(terraformjson.Event(msg))
	case ApplyFinishedMsg:
		m.done, m.err, m.exitCode = true, msg.Err, msg.ExitCode
		return m, tea.Quit
	}
	return m, nil
}

func (m *ApplyModel) consume(event terraformjson.Event) {
	if event.Type == "outputs" && event.Outputs != nil {
		m.outputs = event.Outputs
	}
	if event.Diagnostic != nil {
		key := event.Diagnostic.Severity + "\x00" + event.Diagnostic.Summary + "\x00" + event.Diagnostic.Detail
		group := m.diagnostics[key]
		if group == nil {
			group = &diagnosticGroup{diagnostic: *event.Diagnostic, addresses: make(map[string]struct{})}
			m.diagnostics[key] = group
		}
		group.count++
		if event.Diagnostic.Address != "" {
			group.addresses[event.Diagnostic.Address] = struct{}{}
		}
	}
	if event.Hook == nil || event.Hook.Resource.Address == "" {
		return
	}
	address := event.Hook.Resource.Address
	resource := m.resources[address]
	resource.address = address
	if event.Hook.Action != "" {
		resource.action = event.Hook.Action
	}
	switch event.Type {
	case "apply_start", "ephemeral_op_start":
		resource.state, resource.started = "running", time.Now()
	case "apply_progress", "ephemeral_op_progress":
		resource.state = "running"
		resource.elapsed = time.Duration(event.Hook.ElapsedSeconds) * time.Second
	case "apply_complete", "ephemeral_op_complete":
		resource.state = "complete"
		resource.elapsed = time.Duration(event.Hook.ElapsedSeconds) * time.Second
	case "apply_errored", "ephemeral_op_errored":
		resource.state = "failed"
		resource.elapsed = time.Duration(event.Hook.ElapsedSeconds) * time.Second
	}
	m.resources[address] = resource
}

func (m ApplyModel) View() string {
	elapsed := time.Since(m.started).Round(100 * time.Millisecond)
	counts := m.counts()
	var body strings.Builder
	body.WriteString(m.theme.Title.Render("tf"))
	body.WriteString("  ")
	if m.done && m.err != nil {
		body.WriteString(m.theme.Failure.Render("Apply failed"))
	} else if m.done {
		body.WriteString(m.theme.Success.Render("Apply complete"))
	} else {
		body.WriteString("Applying infrastructure")
	}
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", elapsed)))
	body.WriteString("\n\n ")
	if !m.done {
		body.WriteString(m.spinner.View() + " ")
	}
	body.WriteString(fmt.Sprintf("%d active", counts["running"]))
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d pending  ·  %d complete", counts["pending"], counts["complete"])))
	if counts["failed"] > 0 {
		body.WriteString(m.theme.Failure.Render(fmt.Sprintf("  ·  %d failed", counts["failed"])))
	}

	resources := m.visibleResources()
	visible := 12
	if len(resources) < visible {
		visible = len(resources)
	}
	for _, resource := range resources[:visible] {
		body.WriteString("\n\n   ")
		body.WriteString(m.renderResource(resource))
	}
	if len(resources) > visible {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … and %d more", len(resources)-visible)))
	}
	if len(m.diagnostics) > 0 {
		groups := make([]*diagnosticGroup, 0, len(m.diagnostics))
		for _, group := range m.diagnostics {
			groups = append(groups, group)
		}
		sort.Slice(groups, func(i, j int) bool { return groups[i].diagnostic.Severity > groups[j].diagnostic.Severity })
		for _, group := range groups {
			body.WriteString("\n\n   ")
			style := m.theme.Replace
			icon := m.icons.Warning
			if group.diagnostic.Severity == "error" {
				style, icon = m.theme.Failure, m.icons.Failure
			}
			body.WriteString(style.Render(icon + " " + group.diagnostic.Summary))
			if context := diagnosticContext(group); context != "" {
				body.WriteString("\n   " + m.theme.Update.Render(context))
			}
		}
	}
	if m.done && counts["failed"] == 0 {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Success.Render(fmt.Sprintf("%s %s completed successfully", m.icons.Success, plural(counts["complete"], "resource"))))
	}
	if m.done {
		renderOutputs(&body, m.outputs, m.theme, m.width)
	}
	body.WriteString("\n")
	return body.String()
}

func (m ApplyModel) counts() map[string]int {
	counts := make(map[string]int)
	for _, resource := range m.resources {
		counts[resource.state]++
	}
	return counts
}

func (m ApplyModel) orderedResources() []applyResource {
	resources := make([]applyResource, 0, len(m.resources))
	for _, resource := range m.resources {
		resources = append(resources, resource)
	}
	weight := map[string]int{"failed": 0, "running": 1, "pending": 2, "complete": 3}
	sort.Slice(resources, func(i, j int) bool {
		if weight[resources[i].state] != weight[resources[j].state] {
			return weight[resources[i].state] < weight[resources[j].state]
		}
		if resources[i].state == "running" {
			return resources[i].started.Before(resources[j].started)
		}
		return resources[i].address < resources[j].address
	})
	return resources
}

func (m ApplyModel) visibleResources() []applyResource {
	ordered := m.orderedResources()
	visible := make([]applyResource, 0, len(ordered))
	for _, resource := range ordered {
		if resource.state != "complete" {
			visible = append(visible, resource)
		}
	}
	return visible
}

func (m ApplyModel) renderResource(resource applyResource) string {
	elapsed := resource.elapsed
	if resource.state == "running" && elapsed == 0 {
		elapsed = time.Since(resource.started).Round(time.Second)
	}
	suffix := ""
	if elapsed > 0 {
		suffix = m.theme.Muted.Render("  " + elapsed.String())
	}
	switch resource.state {
	case "running":
		return m.spinner.View() + " " + resource.address + suffix
	case "failed":
		return m.theme.Failure.Render(m.icons.Failure+" "+resource.address) + suffix
	case "complete":
		return m.theme.Success.Render(m.icons.Success+" "+resource.address) + suffix
	default:
		return m.theme.Muted.Render("· " + resource.address)
	}
}
