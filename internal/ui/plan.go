// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"tf/internal/terraformjson"
)

type EngineEventMsg terraformjson.Event

type PlanFinishedMsg struct {
	Err      error
	ExitCode int
}

type PlanReadyMsg struct {
	Plan     terraformjson.Plan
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
	theme        Theme
	icons        Icons
	spinner      spinner.Model
	started      time.Time
	duration     time.Duration
	width        int
	height       int
	active       map[string]activeResource
	checked      map[string]struct{}
	dataReads    map[string]struct{}
	changes      []terraformjson.Change
	diagnostics  map[string]*diagnosticGroup
	phase        string
	done         bool
	err          error
	exitCode     int
	iconHint     bool
	interactive  bool
	applyMode    bool
	autoApply    bool
	applyable    bool
	decision     string
	details      map[string]terraformjson.ResourceChange
	cursor       int
	viewMode     string
	filtering    bool
	filter       textinput.Model
	logs         []string
	detailScroll int
	outputs      map[string]terraformjson.OutputValue
}

func NewPlanModel(iconMode string, iconHint ...bool) PlanModel {
	if iconMode == "auto" {
		iconMode = "unicode"
	}
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA"))
	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = "filter resources"
	filter.CharLimit = 160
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
		details:     make(map[string]terraformjson.ResourceChange),
		viewMode:    "summary",
		filter:      filter,
	}
	if len(iconHint) > 0 {
		model.iconHint = iconHint[0]
	}
	return model
}

func (m *PlanModel) ConfigureReview(interactive, applyMode bool, autoApply ...bool) {
	m.interactive = interactive
	m.applyMode = applyMode
	if len(autoApply) > 0 {
		m.autoApply = autoApply[0]
	}
}

func (m *PlanModel) LoadPlan(plan terraformjson.Plan) {
	m.ready(PlanReadyMsg{Plan: plan})
}

func (m PlanModel) Decision() string { return m.decision }
func (m PlanModel) Done() bool       { return m.done }

func (m PlanModel) Init() tea.Cmd { return m.spinner.Tick }

func (m PlanModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
	case PlanReadyMsg:
		m.ready(msg)
		if m.autoApply && m.err == nil && len(m.changes) > 0 && m.applyable {
			m.decision = "apply"
			return m, tea.Quit
		}
		if !m.interactive || m.err != nil || len(m.changes) == 0 {
			return m, tea.Quit
		}
	case PlanFinishedMsg:
		m.done = true
		m.duration = time.Since(m.started)
		m.err = msg.Err
		m.exitCode = msg.ExitCode
		return m, tea.Quit
	case tea.KeyMsg:
		if !m.done {
			if msg.String() == "ctrl+c" {
				m.decision = "interrupt"
				return m, tea.Quit
			}
			return m, nil
		}
		return m.handleKey(msg)
	}
	if m.filtering {
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *PlanModel) ready(msg PlanReadyMsg) {
	m.done = true
	m.duration = time.Since(m.started)
	m.err = msg.Err
	m.exitCode = msg.ExitCode
	m.applyable = msg.Plan.Applyable
	m.outputs = msg.Plan.PlannedValues.Outputs
	if msg.Err != nil {
		return
	}
	var changes []terraformjson.Change
	for _, detail := range msg.Plan.ResourceChanges {
		action := detail.Action()
		if action == "no-op" || action == "unknown" {
			continue
		}
		m.details[detail.Address] = detail
		changes = append(changes, terraformjson.Change{
			Resource: terraformjson.Resource{Address: detail.Address, Module: detail.ModuleAddress, Type: detail.Type, Name: detail.Name, Key: detail.Index},
			Action:   action,
		})
	}
	if len(changes) > 0 || len(msg.Plan.ResourceChanges) > 0 {
		m.changes = changes
	}
}

func (m PlanModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch msg.String() {
		case "enter", "esc":
			m.filtering = false
			m.filter.Blur()
			m.cursor = 0
			return m, nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "ctrl+c":
		m.decision = "interrupt"
		return m, tea.Quit
	case "q":
		m.decision = "cancel"
		return m, tea.Quit
	case "up", "k":
		if m.viewMode == "detail" {
			if m.detailScroll > 0 {
				m.detailScroll--
			}
		} else if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.viewMode == "detail" {
			if detail, ok := m.selectedDetail(); ok && m.detailScroll < len(terraformjson.Diff(detail))-1 {
				m.detailScroll++
			}
		} else if m.cursor < len(m.filteredChanges())-1 {
			m.cursor++
		}
	case "enter":
		if m.viewMode == "detail" {
			m.viewMode = "summary"
		} else if len(m.filteredChanges()) > 0 {
			m.viewMode = "detail"
			m.detailScroll = 0
		}
	case "esc":
		m.viewMode = "summary"
	case "/":
		m.filtering = true
		m.filter.Focus()
		return m, textinput.Blink
	case "w":
		if m.viewMode == "warnings" {
			m.viewMode = "summary"
		} else {
			m.viewMode = "warnings"
		}
	case "l":
		if m.viewMode == "logs" {
			m.viewMode = "summary"
		} else {
			m.viewMode = "logs"
		}
	case "ctrl+a":
		if m.applyMode && m.applyable {
			m.decision = "apply"
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *PlanModel) consume(event terraformjson.Event) {
	if event.Message != "" {
		m.logs = append(m.logs, event.Message)
	}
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
	active := make([]activeResource, 0, len(m.active))
	for _, resource := range m.active {
		if time.Since(resource.started) >= 750*time.Millisecond {
			active = append(active, resource)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].started.Before(active[j].started) })
	body.WriteString("\n   ")
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked  ·  %d active (%d long-running)  ·  %d data sources", len(m.checked), len(m.active), len(active), len(m.dataReads))))
	limit := min(6, len(active))
	for index, resource := range active[:limit] {
		if index == 0 {
			body.WriteString("\n\n   ")
		} else {
			body.WriteString("\n   ")
		}
		body.WriteString(m.theme.Muted.Render(m.icons.Running))
		body.WriteString(" ")
		body.WriteString(shorten(resource.address, max(30, m.width-16)))
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", time.Since(resource.started).Round(time.Second))))
	}
	omitted := len(m.active) - limit
	if omitted > 0 && limit == 0 {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … %s started recently", plural(omitted, "active operation"))))
	} else if omitted > 0 {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n     … and %d more active", omitted)))
	}
	body.WriteString("\n")
	return body.String()
}

func (m PlanModel) finalView() string {
	elapsed := m.duration.Round(100 * time.Millisecond)
	var body strings.Builder
	body.WriteString(m.theme.Title.Render("tf"))
	body.WriteString("  ")
	if m.err != nil && m.exitCode != 2 {
		body.WriteString(m.theme.Failure.Render("Plan failed"))
	} else if m.applyMode && len(m.changes) == 0 {
		body.WriteString(m.theme.Success.Render("Apply complete"))
	} else {
		body.WriteString(m.theme.Success.Render("Plan complete"))
	}
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", elapsed)))
	body.WriteString("\n\n")
	if m.viewMode == "detail" {
		m.renderDetail(&body)
		m.renderReviewFooter(&body)
		return body.String() + "\n"
	}
	if m.viewMode == "warnings" {
		m.renderDiagnostics(&body)
		m.renderReviewFooter(&body)
		return body.String() + "\n"
	}
	if m.viewMode == "logs" {
		m.renderLogs(&body)
		m.renderReviewFooter(&body)
		return body.String() + "\n"
	}

	changes := m.filteredChanges()
	if len(changes) == 0 && m.err == nil {
		if m.filter.Value() != "" && len(m.changes) > 0 {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf(" No resources match %q", m.filter.Value())))
		} else {
			body.WriteString(" ")
			body.WriteString(m.theme.Success.Render(m.icons.Success + " Infrastructure is up to date"))
			body.WriteString("\n   ")
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked · no changes", len(m.checked))))
		}
	} else if len(changes) > 0 {
		counts := changeCounts(m.changes)
		body.WriteString(fmt.Sprintf(" %d changes", len(m.changes)))
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d create  ·  %d update  ·  %d replace  ·  %d destroy", counts["create"], counts["update"], counts["replace"], counts["delete"])))
		start, end := m.changeWindow(len(changes))
		for index := start; index < end; index++ {
			change := changes[index]
			body.WriteString("\n\n   ")
			if m.interactive && index == m.cursor {
				body.WriteString(m.theme.Title.Render(m.icons.Inspect + " "))
			} else {
				body.WriteString("  ")
			}
			body.WriteString(m.renderChange(change))
		}
		if end < len(changes) {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … %d more", len(changes)-end)))
		}
	}
	if m.applyMode && len(m.changes) == 0 {
		renderOutputs(&body, m.outputs, m.theme, m.width)
	}

	m.renderDiagnostics(&body)
	if m.iconHint {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Muted.Render("Nerd Font mode is unverified · run `tf icons` to confirm or fall back"))
	}
	if m.filtering {
		body.WriteString("\n\n ")
		body.WriteString(m.filter.View())
	}
	m.renderReviewFooter(&body)
	body.WriteString("\n")
	return body.String()
}

func (m PlanModel) filteredChanges() []terraformjson.Change {
	changes := sortedChanges(m.changes)
	query := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	if query == "" {
		return changes
	}
	filtered := make([]terraformjson.Change, 0, len(changes))
	for _, change := range changes {
		haystack := strings.ToLower(change.Resource.Address + " " + change.Action + " " + change.Resource.Type)
		if strings.Contains(haystack, query) {
			filtered = append(filtered, change)
		}
	}
	return filtered
}

func (m PlanModel) changeWindow(length int) (int, int) {
	limit := 12
	if m.height > 12 {
		limit = max(4, (m.height-10)/2)
	}
	if length <= limit {
		return 0, length
	}
	start := m.cursor - limit/2
	if start < 0 {
		start = 0
	}
	if start+limit > length {
		start = length - limit
	}
	return start, start + limit
}

func (m PlanModel) renderDetail(body *strings.Builder) {
	changes := m.filteredChanges()
	if len(changes) == 0 {
		body.WriteString(m.theme.Muted.Render(" No selected resource"))
		return
	}
	index := min(m.cursor, len(changes)-1)
	change := changes[index]
	body.WriteString(" ")
	body.WriteString(m.renderChange(change))
	detail, ok := m.details[change.Resource.Address]
	if !ok {
		body.WriteString("\n\n   ")
		body.WriteString(m.theme.Muted.Render("Detailed plan data is unavailable for this resource."))
		return
	}
	if reason := detail.Change.ActionReason; reason != "" {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Replace.Render(strings.ReplaceAll(reason, "_", " ")))
	}
	lines := terraformjson.Diff(detail)
	if len(lines) == 0 {
		body.WriteString("\n\n   ")
		body.WriteString(m.theme.Muted.Render("No attribute-level differences to display."))
		return
	}
	limit := len(lines)
	if m.height > 0 {
		limit = min(limit, max(5, m.height-9))
	}
	start := min(m.detailScroll, max(0, len(lines)-1))
	end := min(len(lines), start+limit)
	for _, line := range lines[start:end] {
		body.WriteString("\n\n   ")
		body.WriteString(m.renderDiffLine(line))
	}
	if end < len(lines) {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … %d more attributes", len(lines)-end)))
	}
}

func (m PlanModel) selectedDetail() (terraformjson.ResourceChange, bool) {
	changes := m.filteredChanges()
	if len(changes) == 0 {
		return terraformjson.ResourceChange{}, false
	}
	change := changes[min(m.cursor, len(changes)-1)]
	detail, ok := m.details[change.Resource.Address]
	return detail, ok
}

func (m PlanModel) renderDiffLine(line terraformjson.DiffLine) string {
	path := m.theme.Muted.Render(line.Path)
	switch line.Kind {
	case "create":
		return m.theme.Create.Render(m.icons.Create+" ") + path + "  " + m.theme.Create.Render(line.After)
	case "delete":
		return m.theme.Destroy.Render(m.icons.Destroy+" ") + path + "  " + m.theme.Destroy.Render(line.Before)
	default:
		return m.theme.Update.Render(m.icons.Update+" ") + path + "  " + m.theme.Destroy.Render(line.Before) + m.theme.Muted.Render(" → ") + m.theme.Create.Render(line.After)
	}
}

func (m PlanModel) renderLogs(body *strings.Builder) {
	body.WriteString(m.theme.Title.Render(" Raw Terraform events"))
	limit := 20
	if m.height > 8 {
		limit = m.height - 8
	}
	start := max(0, len(m.logs)-limit)
	for _, line := range m.logs[start:] {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render(shorten(line, max(30, m.width-6))))
	}
	if len(m.logs) == 0 {
		body.WriteString("\n   " + m.theme.Muted.Render("No log messages."))
	}
}

func (m PlanModel) renderReviewFooter(body *strings.Builder) {
	if !m.interactive || (m.viewMode == "summary" && len(m.changes) == 0) {
		return
	}
	body.WriteString("\n\n ")
	footer := "↑/↓ navigate   enter inspect   / filter   w warnings   l logs"
	if m.viewMode != "summary" {
		footer = "esc back   " + footer
	}
	if m.applyMode && m.applyable {
		footer += "   ctrl+a apply"
	} else if m.applyMode {
		footer += "   apply unavailable"
	}
	footer += "   q close"
	body.WriteString(m.theme.Muted.Render(footer))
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
