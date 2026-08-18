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

type EngineEventMsg terraformjson.Event

type PlanFinishedMsg struct {
	Err      error
	ExitCode int
}

type activeResource struct {
	address string
	started time.Time
	kind    string
}

type diagnosticGroup struct {
	diagnostic terraformjson.Diagnostic
	count      int
	addresses  map[string]struct{}
}

type PlanModel struct {
	theme       Theme
	icons       Icons
	spinner     spinner.Model
	started     time.Time
	width       int
	active      map[string]activeResource
	checked     map[string]struct{}
	dataReads   map[string]struct{}
	changes     []terraformjson.Change
	diagnostics map[string]*diagnosticGroup
	phase       string
	done        bool
	err         error
	exitCode    int
	iconHint    bool
}

func NewPlanModel(iconMode string, iconHint ...bool) PlanModel {
	if iconMode == "auto" {
		iconMode = "unicode"
	}
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA"))
	model := PlanModel{
		theme:       DefaultTheme(),
		icons:       IconTheme(iconMode),
		spinner:     s,
		started:     time.Now(),
		active:      make(map[string]activeResource),
		checked:     make(map[string]struct{}),
		dataReads:   make(map[string]struct{}),
		diagnostics: make(map[string]*diagnosticGroup),
		phase:       "refresh",
	}
	if len(iconHint) > 0 {
		model.iconHint = iconHint[0]
	}
	return model
}

func (m PlanModel) Init() tea.Cmd { return m.spinner.Tick }

func (m PlanModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case EngineEventMsg:
		m.consume(terraformjson.Event(msg))
	case PlanFinishedMsg:
		m.done = true
		m.err = msg.Err
		m.exitCode = msg.ExitCode
		return m, tea.Quit
	}
	return m, nil
}

func (m *PlanModel) consume(event terraformjson.Event) {
	switch event.Type {
	case "refresh_start":
		m.start(event, "refresh")
	case "refresh_complete":
		m.complete(event)
	case "apply_start":
		if event.Hook != nil && event.Hook.Action == "read" {
			m.start(event, "read")
		}
	case "apply_complete", "apply_errored":
		m.complete(event)
	case "planned_change":
		m.phase = "changes"
		if event.Change != nil {
			m.changes = append(m.changes, *event.Change)
		}
	case "change_summary":
		m.phase = "changes"
	case "diagnostic":
		if event.Diagnostic != nil {
			m.addDiagnostic(*event.Diagnostic)
		}
	}
}

func (m *PlanModel) start(event terraformjson.Event, kind string) {
	if event.Hook == nil || event.Hook.Resource.Address == "" {
		return
	}
	address := event.Hook.Resource.Address
	m.active[address] = activeResource{address: address, started: time.Now(), kind: kind}
	if kind == "read" {
		m.dataReads[address] = struct{}{}
	}
}

func (m *PlanModel) complete(event terraformjson.Event) {
	if event.Hook == nil || event.Hook.Resource.Address == "" {
		return
	}
	address := event.Hook.Resource.Address
	delete(m.active, address)
	m.checked[address] = struct{}{}
}

func (m *PlanModel) addDiagnostic(d terraformjson.Diagnostic) {
	key := d.Severity + "\x00" + d.Summary + "\x00" + d.Detail
	group := m.diagnostics[key]
	if group == nil {
		group = &diagnosticGroup{diagnostic: d, addresses: make(map[string]struct{})}
		m.diagnostics[key] = group
	}
	group.count++
	if d.Address != "" {
		group.addresses[d.Address] = struct{}{}
	}
}

func (m PlanModel) View() string {
	if m.done {
		return m.finalView()
	}
	return m.progressView()
}

func (m PlanModel) progressView() string {
	elapsed := time.Since(m.started).Round(time.Second)
	title := m.theme.Title.Render("tf") + "  " + m.theme.Muted.Render("Planning infrastructure")
	header := title + m.theme.Muted.Render(fmt.Sprintf("  %s", elapsed))

	var body strings.Builder
	body.WriteString(header)
	body.WriteString("\n\n ")
	body.WriteString(m.spinner.View())
	if m.phase == "changes" {
		body.WriteString(" Calculating changes…")
	} else {
		body.WriteString(" Refreshing infrastructure")
	}
	body.WriteString("\n   ")
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked  ·  %d active  ·  %d data sources", len(m.checked), len(m.active), len(m.dataReads))))

	active := make([]activeResource, 0, len(m.active))
	for _, resource := range m.active {
		if time.Since(resource.started) >= 750*time.Millisecond {
			active = append(active, resource)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].started.Before(active[j].started) })
	limit := min(6, len(active))
	for _, resource := range active[:limit] {
		body.WriteString("\n\n   ")
		body.WriteString(m.theme.Muted.Render(m.icons.Running))
		body.WriteString(" ")
		body.WriteString(shorten(resource.address, max(30, m.width-16)))
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", time.Since(resource.started).Round(time.Second))))
	}
	if len(active) > limit {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … and %d more", len(active)-limit)))
	}
	body.WriteString("\n")
	return body.String()
}

func (m PlanModel) finalView() string {
	elapsed := time.Since(m.started).Round(100 * time.Millisecond)
	var body strings.Builder
	body.WriteString(m.theme.Title.Render("tf"))
	body.WriteString("  ")
	if m.err != nil && m.exitCode != 2 {
		body.WriteString(m.theme.Failure.Render("Plan failed"))
	} else {
		body.WriteString(m.theme.Success.Render("Plan complete"))
	}
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", elapsed)))
	body.WriteString("\n\n")

	changes := sortedChanges(m.changes)
	if len(changes) == 0 && m.err == nil {
		body.WriteString(" ")
		body.WriteString(m.theme.Success.Render(m.icons.Success + " Infrastructure is up to date"))
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked · no changes", len(m.checked))))
	} else if len(changes) > 0 {
		counts := changeCounts(changes)
		body.WriteString(fmt.Sprintf(" %d changes", len(changes)))
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d create  ·  %d update  ·  %d replace  ·  %d destroy", counts["create"], counts["update"], counts["replace"], counts["delete"])))
		for _, change := range changes {
			body.WriteString("\n\n   ")
			body.WriteString(m.renderChange(change))
		}
	}

	m.renderDiagnostics(&body)
	if m.iconHint {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Muted.Render("Nerd Font mode is unverified · run `tf icons` to confirm or fall back"))
	}
	body.WriteString("\n")
	return body.String()
}

func (m PlanModel) renderChange(change terraformjson.Change) string {
	label := strings.ToUpper(change.Action)
	icon := m.icons.Update
	style := m.theme.Update
	switch change.Action {
	case "create":
		icon, style = m.icons.Create, m.theme.Create
	case "replace":
		icon, style = m.icons.Replace, m.theme.Replace
	case "delete":
		icon, style = m.icons.Destroy, m.theme.Destroy
	}
	return style.Render(fmt.Sprintf("%s %-7s", icon, label)) + "  " + change.Resource.Address
}

func (m PlanModel) renderDiagnostics(body *strings.Builder) {
	if len(m.diagnostics) == 0 {
		return
	}
	groups := make([]*diagnosticGroup, 0, len(m.diagnostics))
	totalWarnings := 0
	totalErrors := 0
	for _, group := range m.diagnostics {
		groups = append(groups, group)
		if group.diagnostic.Severity == "warning" {
			totalWarnings += group.count
		} else if group.diagnostic.Severity == "error" {
			totalErrors += group.count
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].diagnostic.Severity > groups[j].diagnostic.Severity })
	body.WriteString("\n\n ")
	if totalErrors > 0 {
		body.WriteString(m.theme.Failure.Render(fmt.Sprintf("%s %s", m.icons.Failure, plural(totalErrors, "error"))))
		if totalWarnings > 0 {
			body.WriteString(m.theme.Muted.Render(" · "))
		}
	}
	if totalWarnings > 0 {
		body.WriteString(m.theme.Replace.Render(fmt.Sprintf("%s %s", m.icons.Warning, plural(totalWarnings, "warning"))))
	}
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf(" · %d unique issues", len(groups))))
	for _, group := range groups {
		body.WriteString("\n\n   ")
		body.WriteString(group.diagnostic.Summary)
		if group.count > 1 {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ×%d", group.count)))
		}
		if context := diagnosticContext(group); context != "" {
			body.WriteString("\n   ")
			body.WriteString(m.theme.Update.Render(context))
		}
		if group.diagnostic.Detail != "" {
			body.WriteString("\n   ")
			body.WriteString(m.theme.Muted.Render(firstLine(group.diagnostic.Detail)))
		}
	}
}

func sortedChanges(changes []terraformjson.Change) []terraformjson.Change {
	result := append([]terraformjson.Change(nil), changes...)
	weight := map[string]int{"replace": 0, "delete": 1, "update": 2, "create": 3, "read": 4, "noop": 5}
	sort.SliceStable(result, func(i, j int) bool {
		wi, iok := weight[result[i].Action]
		wj, jok := weight[result[j].Action]
		if !iok {
			wi = 6
		}
		if !jok {
			wj = 6
		}
		if wi != wj {
			return wi < wj
		}
		return result[i].Resource.Address < result[j].Resource.Address
	})
	return result
}

func changeCounts(changes []terraformjson.Change) map[string]int {
	counts := make(map[string]int)
	for _, change := range changes {
		counts[change.Action]++
	}
	return counts
}

func shorten(value string, width int) string {
	if lipgloss.Width(value) <= width {
		return value
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(value)
	for len(runes) > 0 && lipgloss.Width("…"+string(runes)) > width {
		runes = runes[1:]
	}
	return "…" + string(runes)
}

func firstLine(value string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(value), "\n")
	return line
}

func diagnosticContext(group *diagnosticGroup) string {
	parts := make([]string, 0, 2)
	addresses := make([]string, 0, len(group.addresses))
	resourceTypes := make(map[string]struct{})
	for address := range group.addresses {
		addresses = append(addresses, address)
		if resourceType := resourceTypeFromAddress(address); resourceType != "" {
			resourceTypes[resourceType] = struct{}{}
		}
	}
	sort.Strings(addresses)

	switch {
	case len(addresses) == 1:
		parts = append(parts, addresses[0])
	case len(resourceTypes) == 1:
		for resourceType := range resourceTypes {
			parts = append(parts, fmt.Sprintf("%s · %s", resourceType, plural(len(addresses), "resource")))
		}
	case len(addresses) > 1:
		parts = append(parts, fmt.Sprintf("%s + %d others", addresses[0], len(addresses)-1))
	case group.diagnostic.Snippet != nil && group.diagnostic.Snippet.Context != nil:
		context := strings.TrimSpace(*group.diagnostic.Snippet.Context)
		context = strings.TrimPrefix(context, "with ")
		parts = append(parts, context)
	}

	if source := group.diagnostic.Range; source != nil && source.Filename != "" {
		parts = append(parts, fmt.Sprintf("%s:%d", source.Filename, source.Start.Line))
	}
	return strings.Join(parts, " · ")
}

func resourceTypeFromAddress(address string) string {
	parts := strings.Split(address, ".")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2]
}

func plural(count int, noun string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", count, noun)
}
