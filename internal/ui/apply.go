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
	order   int
	started time.Time
	elapsed time.Duration
}

type ApplyModel struct {
	theme       Theme
	icons       Icons
	spinner     spinner.Model
	started     time.Time
	duration    time.Duration
	width       int
	height      int
	resources   map[string]applyResource
	diagnostics map[string]*diagnosticGroup
	done        bool
	err         error
	exitCode    int
	outputs     map[string]terraformjson.OutputValue
	interactive bool
	cursor      int
	detail      bool
	nextOrder   int
	interrupt   func()
	interrupts  int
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
	for index, change := range plan.ResourceChanges {
		action := change.Action()
		if action == "no-op" || action == "unknown" {
			continue
		}
		m.resources[change.Address] = applyResource{address: change.Address, action: action, state: "pending", order: index}
		m.nextOrder = index + 1
	}
	return m
}

func (m *ApplyModel) ConfigureInteractive(interactive bool) { m.interactive = interactive }

// ConfigureInterrupt sets how a Ctrl+C key press during an active apply is
// forwarded to the engine. Every press is forwarded; the engine decides how to
// handle first and repeated interrupts.
func (m *ApplyModel) ConfigureInterrupt(interrupt func()) { m.interrupt = interrupt }

func (m ApplyModel) Init() tea.Cmd { return m.spinner.Tick }

func (m ApplyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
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
		m.duration = time.Since(m.started)
		if m.interactive && m.err != nil && m.interrupts == 0 {
			return m, nil
		}
		return m, tea.Quit
	case tea.KeyMsg:
		if !m.done && msg.String() == "ctrl+c" && m.interrupt != nil {
			m.interrupts++
			interrupt := m.interrupt
			return m, func() tea.Msg { interrupt(); return nil }
		}
		if !m.done || m.err == nil || !m.interactive {
			return m, nil
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.failedResources())-1 {
				m.cursor++
			}
		case "enter":
			if len(m.failedResources()) > 0 {
				m.detail = true
			}
		case "esc":
			m.detail = false
		}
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
	resource, known := m.resources[address]
	if !known {
		resource.order = m.nextOrder
		m.nextOrder++
	}
	resource.address = address
	if event.Hook.Action != "" {
		resource.action = event.Hook.Action
	}
	switch event.Type {
	case "apply_start", "ephemeral_op_start":
		resource.state = "running"
		if resource.started.IsZero() {
			resource.started = time.Now()
		}
	case "apply_progress", "ephemeral_op_progress":
		resource.state = "running"
		resource.elapsed = resourceElapsed(resource, event.Hook.ElapsedSeconds)
	case "apply_complete", "ephemeral_op_complete":
		resource.state = "complete"
		resource.elapsed = resourceElapsed(resource, event.Hook.ElapsedSeconds)
	case "apply_errored", "ephemeral_op_errored":
		resource.state = "failed"
		resource.elapsed = resourceElapsed(resource, event.Hook.ElapsedSeconds)
	}
	m.resources[address] = resource
}

func (m ApplyModel) View() string {
	elapsed := time.Since(m.started)
	if m.done {
		elapsed = m.duration
	}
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
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", formatApplyElapsed(elapsed))))
	body.WriteString("\n\n ")
	if !m.done {
		body.WriteString(m.spinner.View() + " ")
	}
	body.WriteString(fmt.Sprintf("%d active", counts["running"]))
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d pending  ·  %d complete", counts["pending"], counts["complete"])))
	if counts["failed"] > 0 {
		body.WriteString(m.theme.Failure.Render(fmt.Sprintf("  ·  %d failed", counts["failed"])))
	}
	if !m.done && m.interrupts > 0 {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Replace.Render(fmt.Sprintf("%s Interrupt sent to the engine; waiting for it to stop safely", m.icons.Warning)))
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render("Ctrl+C again sends another interrupt; the engine decides how to respond"))
	}

	if m.detail {
		m.renderFailureDetail(&body)
		m.renderFailureFooter(&body)
		return body.String() + "\n"
	}

	resources := m.orderedResources()
	visible := 12
	if m.height > 8 {
		visible = max(4, m.height-10)
	}
	if len(resources) < visible {
		visible = len(resources)
	}
	for _, resource := range resources[:visible] {
		body.WriteString("\n   ")
		if m.isSelectedFailure(resource) {
			body.WriteString(m.theme.Title.Render(m.icons.Inspect + " "))
		} else {
			body.WriteString("  ")
		}
		body.WriteString(m.renderResource(resource))
	}
	if len(resources) > visible {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n     … and %d more", len(resources)-visible)))
	}
	if len(m.diagnostics) > 0 {
		groups := make([]*diagnosticGroup, 0, len(m.diagnostics))
		for _, group := range m.diagnostics {
			groups = append(groups, group)
		}
		sort.Slice(groups, func(i, j int) bool {
			if groups[i].diagnostic.Severity != groups[j].diagnostic.Severity {
				return diagnosticSeverityWeight(groups[i].diagnostic.Severity) < diagnosticSeverityWeight(groups[j].diagnostic.Severity)
			}
			if groups[i].diagnostic.Summary != groups[j].diagnostic.Summary {
				return groups[i].diagnostic.Summary < groups[j].diagnostic.Summary
			}
			return groups[i].diagnostic.Detail < groups[j].diagnostic.Detail
		})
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
			if group.diagnostic.Detail != "" {
				body.WriteString("\n   " + m.theme.Muted.Render(wrapApplyText(group.diagnostic.Detail, m.width-6, "   ")))
			}
		}
	}
	if m.done && m.err == nil {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Success.Render(fmt.Sprintf("%s %s completed successfully", m.icons.Success, plural(counts["complete"], "resource"))))
	} else if m.done {
		body.WriteString("\n\n ")
		summary := "Apply failed"
		if m.exitCode > 0 {
			summary = fmt.Sprintf("Apply failed: engine exited with status %d", m.exitCode)
		}
		if m.interrupts > 0 {
			summary = fmt.Sprintf("Apply interrupted: engine exited with status %d", m.exitCode)
		}
		body.WriteString(m.theme.Failure.Render(m.icons.Failure + " " + summary))
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d completed before stopping", counts["complete"])))
	}
	if m.done {
		renderOutputs(&body, m.outputs, m.theme, m.width)
	}
	m.renderFailureFooter(&body)
	body.WriteString("\n")
	return body.String()
}

func formatApplyElapsed(elapsed time.Duration) string {
	if elapsed >= 10*time.Second {
		return elapsed.Round(time.Second).String()
	}
	return elapsed.Round(100 * time.Millisecond).String()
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
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].order < resources[j].order
	})
	return resources
}

func (m ApplyModel) renderResource(resource applyResource) string {
	elapsed := resource.elapsed
	if resource.state == "running" {
		elapsed = time.Since(resource.started).Round(time.Second)
	}
	suffix := ""
	if resource.state != "pending" {
		duration := elapsed.String()
		if elapsed < time.Second && resource.state != "running" {
			duration = "<1s"
		}
		suffix = m.theme.Muted.Render("  " + duration)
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

func resourceElapsed(resource applyResource, reportedSeconds int) time.Duration {
	reported := time.Duration(reportedSeconds) * time.Second
	if !resource.started.IsZero() {
		return max(time.Since(resource.started).Round(time.Second), reported)
	}
	return reported
}

func (m ApplyModel) failedResources() []applyResource {
	var failed []applyResource
	for _, resource := range m.orderedResources() {
		if resource.state == "failed" {
			failed = append(failed, resource)
		}
	}
	return failed
}

func (m ApplyModel) isSelectedFailure(resource applyResource) bool {
	if !m.interactive || !m.done || m.err == nil || resource.state != "failed" {
		return false
	}
	failed := m.failedResources()
	return len(failed) > 0 && failed[min(m.cursor, len(failed)-1)].address == resource.address
}

func (m ApplyModel) renderFailureDetail(body *strings.Builder) {
	failed := m.failedResources()
	if len(failed) == 0 {
		return
	}
	resource := failed[min(m.cursor, len(failed)-1)]
	body.WriteString("\n\n ")
	body.WriteString(m.theme.Failure.Render(m.icons.Failure + " " + resource.address))
	groups := m.diagnosticGroupsFor(resource.address)
	if len(groups) == 0 {
		body.WriteString("\n   " + m.theme.Muted.Render("No resource-specific diagnostic was emitted. Review the engine error below."))
	}
	for _, group := range groups {
		body.WriteString("\n\n   ")
		body.WriteString(m.theme.Failure.Render(group.diagnostic.Summary))
		if context := diagnosticContext(group); context != "" {
			body.WriteString("\n   " + m.theme.Update.Render(context))
		}
		if group.diagnostic.Detail != "" {
			body.WriteString("\n   " + wrapApplyText(group.diagnostic.Detail, m.width-6, "   "))
		}
	}
}

func (m ApplyModel) diagnosticGroupsFor(address string) []*diagnosticGroup {
	var groups []*diagnosticGroup
	for _, group := range m.diagnostics {
		_, matches := group.addresses[address]
		if matches || len(group.addresses) == 0 {
			groups = append(groups, group)
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].diagnostic.Summary != groups[j].diagnostic.Summary {
			return groups[i].diagnostic.Summary < groups[j].diagnostic.Summary
		}
		return groups[i].diagnostic.Detail < groups[j].diagnostic.Detail
	})
	return groups
}

func (m ApplyModel) renderFailureFooter(body *strings.Builder) {
	if !m.interactive || !m.done || m.err == nil {
		return
	}
	body.WriteString("\n\n ")
	footer := "↑/↓ failed resources   enter inspect   q close"
	if m.detail {
		footer = "esc back   " + footer
	}
	body.WriteString(m.theme.Muted.Render(wrapFooter(footer, m.width-2)))
}

func wrapApplyText(value string, width int, indent string) string {
	if width <= 0 {
		return value
	}
	var lines []string
	for _, paragraph := range strings.Split(strings.TrimSpace(value), "\n") {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		line := words[0]
		for _, word := range words[1:] {
			if lipgloss.Width(line+" "+word) <= width {
				line += " " + word
			} else {
				lines = append(lines, line)
				line = word
			}
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"+indent)
}
