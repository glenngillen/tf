// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"encoding/json"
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

type beginApplyMsg struct{}

func beginApply() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return beginApplyMsg{} })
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
	theme              Theme
	icons              Icons
	spinner            spinner.Model
	started            time.Time
	duration           time.Duration
	width              int
	height             int
	active             map[string]activeResource
	checked            map[string]struct{}
	dataReads          map[string]struct{}
	changes            []terraformjson.Change
	drift              []terraformjson.Change
	diagnostics        map[string]*diagnosticGroup
	phase              string
	done               bool
	err                error
	exitCode           int
	iconHint           bool
	interactive        bool
	applyMode          bool
	autoApply          bool
	applyable          bool
	decision           string
	confirmingApply    bool
	approvalAccepted   bool
	details            map[string]terraformjson.ResourceChange
	cursor             int
	viewMode           string
	filtering          bool
	filter             textinput.Model
	filterStatusFocus  bool
	filterActionCursor int
	filterActions      map[string]bool
	logs               []string
	detailScroll       int
	detailHorizontal   int
	outputs            map[string]terraformjson.OutputValue
	outputChanges      map[string]terraformjson.DetailedChange
	planComplete       *bool
	deferred           []terraformjson.DeferredResourceChange
	actionInvocations  []terraformjson.ActionInvocation
	checks             []terraformjson.CheckResult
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
	filter.Placeholder = "name or status:replace"
	filter.CharLimit = 160
	model := PlanModel{
		theme:         DefaultTheme(),
		icons:         IconTheme(iconMode),
		spinner:       s,
		started:       time.Now(),
		active:        make(map[string]activeResource),
		checked:       make(map[string]struct{}),
		dataReads:     make(map[string]struct{}),
		diagnostics:   make(map[string]*diagnosticGroup),
		phase:         "refresh",
		details:       make(map[string]terraformjson.ResourceChange),
		viewMode:      "summary",
		filter:        filter,
		filterActions: make(map[string]bool),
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
		if m.autoApply && m.err == nil && m.hasApplicableChanges() && m.applyable {
			m.decision = "apply"
			return m, tea.Quit
		}
		if !m.interactive || m.err != nil || !m.hasReviewContent() {
			return m, tea.Quit
		}
	case PlanFinishedMsg:
		m.done = true
		m.duration = time.Since(m.started)
		m.err = msg.Err
		m.exitCode = msg.ExitCode
		return m, tea.Quit
	case beginApplyMsg:
		m.decision = "apply"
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
	m.outputChanges = msg.Plan.OutputChanges
	m.planComplete = msg.Plan.Complete
	m.deferred = msg.Plan.DeferredChanges
	m.actionInvocations = msg.Plan.ActionInvocations
	m.checks = msg.Plan.Checks
	if msg.Err != nil {
		return
	}
	var changes []terraformjson.Change
	for _, detail := range msg.Plan.ResourceChanges {
		action := detail.Operation()
		if action == "no-op" || (action == "unknown" && len(detail.Change.Actions) == 0) {
			continue
		}
		m.details[detail.Address] = detail
		changes = append(changes, terraformjson.Change{
			Resource:        terraformjson.Resource{Address: detail.Address, Module: detail.ModuleAddress, Type: detail.Type, Name: detail.Name, Key: detail.Index},
			Action:          action,
			PreviousAddress: detail.PreviousAddress,
			ImportID:        importID(detail.Change.Importing),
		})
	}
	if len(changes) > 0 || len(msg.Plan.ResourceChanges) > 0 {
		m.changes = changes
	}
	for _, detail := range msg.Plan.ResourceDrift {
		action := detail.Action()
		if action == "no-op" || action == "unknown" {
			continue
		}
		change := terraformjson.Change{
			Resource: terraformjson.Resource{Address: detail.Address, Module: detail.ModuleAddress, Type: detail.Type, Name: detail.Name, Key: detail.Index},
			Action:   action,
			Drift:    true,
		}
		m.drift = append(m.drift, change)
		m.details[detailKey(change)] = detail
	}
}

func (m PlanModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.confirmingApply {
		switch msg.String() {
		case "ctrl+a":
			m.confirmingApply = false
			m.approvalAccepted = true
			return m, beginApply()
		case "esc":
			m.confirmingApply = false
			return m, nil
		case "q":
			m.decision = "cancel"
			return m, tea.Quit
		case "ctrl+c":
			m.decision = "interrupt"
			return m, tea.Quit
		default:
			return m, nil
		}
	}
	if m.filtering {
		switch msg.String() {
		case "enter", "esc":
			m.filtering = false
			m.filter.Blur()
			m.filterStatusFocus = false
			m.cursor = 0
			return m, nil
		case "tab":
			m.filterStatusFocus = true
			m.filter.Blur()
			return m, nil
		case "shift+tab":
			m.filterStatusFocus = false
			m.filter.Focus()
			return m, textinput.Blink
		case "left", "h":
			if m.filterStatusFocus && m.filterActionCursor > 0 {
				m.filterActionCursor--
				return m, nil
			}
		case "right", "l":
			if m.filterStatusFocus && m.filterActionCursor < len(filterableActions)-1 {
				m.filterActionCursor++
				return m, nil
			}
		case " ":
			if m.filterStatusFocus {
				action := filterableActions[m.filterActionCursor]
				m.filterActions[action] = !m.filterActions[action]
				return m, nil
			}
		}
		if m.filterStatusFocus {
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
	case "left":
		if m.viewMode == "detail" && m.detailHorizontal > 0 {
			m.detailHorizontal--
		}
	case "right":
		if m.viewMode == "detail" && m.detailHorizontal < m.maxDetailHorizontal() {
			m.detailHorizontal++
		}
	case "enter":
		if m.viewMode == "detail" {
			m.viewMode = "summary"
		} else if len(m.filteredChanges()) > 0 {
			m.viewMode = "detail"
			m.detailScroll = 0
			m.detailHorizontal = 0
		}
	case "esc":
		m.viewMode = "summary"
	case "/":
		m.filtering = true
		m.filterStatusFocus = false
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
		if m.applyMode && m.applyable && m.hasApplicableChanges() {
			counts := changeCounts(m.changes)
			if counts["replace"] > 0 || counts["delete"] > 0 {
				m.confirmingApply = true
				return m, nil
			}
			m.approvalAccepted = true
			return m, beginApply()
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
	} else if m.applyMode && !m.hasApplicableChanges() && len(m.drift) == 0 {
		body.WriteString(m.theme.Success.Render("Apply complete"))
	} else {
		body.WriteString(m.theme.Success.Render("Plan complete"))
	}
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %s", elapsed)))
	body.WriteString("\n\n")
	if m.approvalAccepted {
		body.WriteString(" ")
		body.WriteString(m.theme.Success.Render(m.icons.Success + " Approval received"))
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render("Starting apply with the reviewed plan…"))
		return body.String() + "\n"
	}
	if m.confirmingApply {
		m.renderDestructiveConfirmation(&body)
		return body.String() + "\n"
	}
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
	if len(changes) == 0 && len(m.outputChanges) == 0 && len(m.actionInvocations) == 0 && m.err == nil {
		if m.filter.Value() != "" && len(m.changes)+len(m.drift) > 0 {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf(" No resources match %q", m.filter.Value())))
		} else if m.hasPlanCaveats() {
			body.WriteString(" ")
			body.WriteString(m.theme.Muted.Render("No immediate resource changes"))
			body.WriteString("\n   ")
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked", len(m.checked))))
		} else {
			body.WriteString(" ")
			body.WriteString(m.theme.Success.Render(m.icons.Success + " Infrastructure is up to date"))
			body.WriteString("\n   ")
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("%d resources checked · no changes", len(m.checked))))
		}
	} else if len(changes) > 0 {
		counts := changeCounts(m.changes)
		start, end := m.changeWindow(len(changes))
		lastDrift := false
		haveSection := false
		for index := start; index < end; index++ {
			change := changes[index]
			if !haveSection || change.Drift != lastDrift {
				if haveSection {
					body.WriteString("\n")
				}
				body.WriteString("\n ")
				if change.Drift {
					body.WriteString(m.theme.Replace.Render(fmt.Sprintf("Observed drift  ·  %s changed outside configuration", plural(len(m.drift), "resource"))))
					body.WriteString("\n   ")
					body.WriteString(m.renderChangeLegend(m.drift))
				} else {
					body.WriteString(fmt.Sprintf("Planned changes  ·  %d resources", len(m.changes)))
					body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d create  ·  %d update  ·  %d replace  ·  %d destroy", counts["create"], counts["update"], counts["replace"], counts["delete"])))
					if special := counts["move"] + counts["import"] + counts["forget"]; special > 0 {
						body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d move  ·  %d import  ·  %d forget", counts["move"], counts["import"], counts["forget"])))
					}
					if counts["unknown"] > 0 {
						body.WriteString(m.theme.Replace.Render(fmt.Sprintf("  ·  %d unfamiliar", counts["unknown"])))
					}
					body.WriteString("\n   ")
					body.WriteString(m.renderChangeLegend(m.changes))
				}
				haveSection = true
				lastDrift = change.Drift
			}
			body.WriteString("\n   ")
			if m.interactive && index == m.cursor {
				body.WriteString(m.theme.Title.Render(m.icons.Inspect + " "))
			} else {
				body.WriteString("  ")
			}
			body.WriteString(m.renderChangeSummary(change))
		}
		if end < len(changes) {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n\n     … %d more", len(changes)-end)))
		}
	}
	m.renderActionInvocations(&body)
	renderOutputChanges(&body, m.outputChanges, m.theme, m.icons, m.width)
	m.renderChecks(&body)
	if m.planComplete != nil && !*m.planComplete {
		body.WriteString("\n\n ")
		body.WriteString(m.theme.Replace.Render(m.icons.Warning + " Plan is incomplete"))
		if len(m.deferred) > 0 {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf(" · %s deferred", plural(len(m.deferred), "change"))))
		}
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render("Another plan/apply round will be required to converge."))
		m.renderDeferredChanges(&body)
	}
	if m.applyMode && !m.hasApplicableChanges() && len(m.drift) == 0 {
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
		body.WriteString("\n   ")
		body.WriteString(m.renderActionCheckboxes())
		body.WriteString("\n   ")
		body.WriteString(m.theme.Muted.Render("tab statuses · ←/→ choose · space toggle · enter done"))
	}
	m.renderReviewFooter(&body)
	body.WriteString("\n")
	return body.String()
}

func (m PlanModel) renderDestructiveConfirmation(body *strings.Builder) {
	counts := changeCounts(m.changes)
	width := m.width - 4
	if width < 38 {
		width = 38
	}
	if width > 72 {
		width = 72
	}
	banner := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#21070D")).
		Background(lipgloss.Color("#FF5C74")).
		Bold(true).
		Width(width).
		Padding(0, 1)
	danger := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5C74")).Bold(true)

	body.WriteString(" ")
	body.WriteString(banner.Render(m.icons.Alert + "  DESTRUCTIVE APPLY"))
	body.WriteString("\n\n   ")
	body.WriteString(danger.Render("THIS PLAN WILL:"))
	body.WriteString("\n\n     ")
	body.WriteString(danger.Render(fmt.Sprintf("%d", counts["replace"])))
	body.WriteString(fmt.Sprintf(" %s replaced", pluralNoun(counts["replace"], "resource")))
	body.WriteString("\n     ")
	body.WriteString(danger.Render(fmt.Sprintf("%d", counts["delete"])))
	body.WriteString(fmt.Sprintf(" %s destroyed", pluralNoun(counts["delete"], "resource")))
	body.WriteString("\n\n   ")
	body.WriteString(lipgloss.NewStyle().Bold(true).Render("Press Ctrl+A again to apply this exact plan."))
	body.WriteString("\n   ")
	body.WriteString(m.theme.Muted.Render("esc back   q cancel"))
}

func pluralNoun(count int, singular string) string {
	if count == 1 {
		return singular
	}
	return singular + "s"
}

func (m PlanModel) filteredChanges() []terraformjson.Change {
	changes := append(sortedChanges(m.drift), sortedChanges(m.changes)...)
	query := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	if query == "" && !m.hasSelectedActions() {
		return changes
	}
	filtered := make([]terraformjson.Change, 0, len(changes))
	for _, change := range changes {
		if matchesChangeFilter(change, query) && m.matchesSelectedActions(change) {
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
	detail, ok := m.details[detailKey(change)]
	if !ok {
		body.WriteString("\n\n   ")
		body.WriteString(m.theme.Muted.Render("Detailed plan data is unavailable for this resource."))
		return
	}
	if change.PreviousAddress != "" {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Update.Render("moved from " + change.PreviousAddress))
	}
	if change.ImportID != "" {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Create.Render("import ID " + change.ImportID))
	}
	if reason := detail.ActionReason; reason != "" {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Replace.Render(actionReasonLabel(reason)))
	}
	if paths := replacePathLabels(detail.Change.ReplacePaths); len(paths) > 0 {
		body.WriteString("\n   ")
		body.WriteString(m.theme.Replace.Render("forces replacement: " + strings.Join(paths, ", ")))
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
	for index, line := range lines[start:end] {
		if index == 0 {
			body.WriteString("\n\n   ")
		} else {
			body.WriteString("\n   ")
		}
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
	detail, ok := m.details[detailKey(change)]
	return detail, ok
}

func detailKey(change terraformjson.Change) string {
	if change.Drift {
		return "drift\x00" + change.Resource.Address
	}
	return change.Resource.Address
}

func (m PlanModel) renderDiffLine(line terraformjson.DiffLine) string {
	path := m.theme.Muted.Render(line.Path)
	available := 1 << 20
	if m.width > 0 {
		available = max(12, m.width-lipgloss.Width(line.Path)-10)
	}
	switch line.Kind {
	case "create":
		return m.theme.Create.Render(m.icons.Create+" ") + path + "  " + m.theme.Create.Render(horizontalWindow(line.After, available, m.detailHorizontal))
	case "delete":
		return m.theme.Destroy.Render(m.icons.Destroy+" ") + path + "  " + m.theme.Destroy.Render(horizontalWindow(line.Before, available, m.detailHorizontal))
	default:
		beforeWidth := max(5, (available-3)/2)
		afterWidth := max(5, available-3-beforeWidth)
		before := horizontalWindow(line.Before, beforeWidth, m.detailHorizontal)
		after := horizontalWindow(line.After, afterWidth, m.detailHorizontal)
		return m.theme.Update.Render(m.icons.Update+" ") + path + "  " + m.theme.Destroy.Render(before) + m.theme.Muted.Render(" → ") + m.theme.Create.Render(after)
	}
}

func (m PlanModel) maxDetailHorizontal() int {
	detail, ok := m.selectedDetail()
	if !ok {
		return 0
	}
	maximum := 0
	for _, line := range terraformjson.Diff(detail) {
		maximum = max(maximum, len([]rune(line.Before))-1, len([]rune(line.After))-1)
	}
	return maximum
}

func horizontalWindow(value string, width, offset int) string {
	if width <= 1 {
		return "…"
	}
	runes := []rune(value)
	if offset >= len(runes) {
		offset = max(0, len(runes)-1)
	}
	visible := runes[offset:]
	prefix := ""
	if offset > 0 {
		prefix = "…"
	}
	for len(visible) > 0 && lipgloss.Width(prefix+string(visible)) > width {
		visible = visible[:len(visible)-1]
	}
	truncatedRight := offset+len(visible) < len(runes)
	if truncatedRight {
		for len(visible) > 0 && lipgloss.Width(prefix+string(visible)+"…") > width {
			visible = visible[:len(visible)-1]
		}
		return prefix + string(visible) + "…"
	}
	return prefix + string(visible)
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

func (m PlanModel) renderActionInvocations(body *strings.Builder) {
	if len(m.actionInvocations) == 0 {
		return
	}
	actions := append([]terraformjson.ActionInvocation(nil), m.actionInvocations...)
	sort.Slice(actions, func(i, j int) bool { return actions[i].Address < actions[j].Address })
	body.WriteString("\n\n ")
	body.WriteString(m.theme.Title.Render(fmt.Sprintf("Actions (%d)", len(actions))))
	for _, action := range actions {
		address := action.Address
		if address == "" {
			address = strings.Trim(strings.Join([]string{action.Type, action.Name}, "."), ".")
		}
		body.WriteString("\n     ")
		body.WriteString(m.theme.Replace.Render(m.icons.Running + " INVOKE"))
		body.WriteString("  " + address)
		if trigger := action.LifecycleActionTrigger; trigger != nil {
			body.WriteString("\n       ")
			detail := "triggered by " + trigger.TriggeringResourceAddress
			if trigger.ActionTriggerEvent != "" {
				detail += " on " + strings.ReplaceAll(trigger.ActionTriggerEvent, "_", " ")
			}
			body.WriteString(m.theme.Muted.Render(detail))
		}
	}
}

type displayedCheck struct {
	address  string
	status   string
	problems []terraformjson.CheckProblem
}

func (m PlanModel) renderChecks(body *strings.Builder) {
	checks := flattenChecks(m.checks)
	if len(checks) == 0 {
		return
	}
	counts := make(map[string]int)
	for _, check := range checks {
		counts[check.status]++
	}
	body.WriteString("\n\n ")
	if counts["fail"]+counts["error"]+counts["unknown"] == 0 {
		body.WriteString(m.theme.Success.Render(fmt.Sprintf("%s Checks (%d) passed", m.icons.Success, len(checks))))
		return
	}
	body.WriteString(m.theme.Replace.Render(fmt.Sprintf("%s Checks (%d)", m.icons.Warning, len(checks))))
	body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ·  %d failed  ·  %d errors  ·  %d unknown", counts["fail"], counts["error"], counts["unknown"])))
	for _, check := range checks {
		if check.status == "pass" {
			continue
		}
		icon, style := m.icons.Warning, m.theme.Replace
		if check.status == "error" {
			icon, style = m.icons.Failure, m.theme.Failure
		} else if check.status == "unknown" {
			icon, style = m.icons.Running, m.theme.Muted
		}
		body.WriteString("\n     ")
		body.WriteString(style.Render(icon + " " + strings.ToUpper(check.status)))
		body.WriteString("  " + check.address)
		for _, problem := range check.problems {
			if problem.Message != "" {
				body.WriteString("\n       ")
				body.WriteString(m.theme.Muted.Render(problem.Message))
			}
		}
	}
}

func flattenChecks(results []terraformjson.CheckResult) []displayedCheck {
	var checks []displayedCheck
	for _, result := range results {
		if len(result.Instances) == 0 {
			checks = append(checks, displayedCheck{address: result.Address.ToDisplay, status: result.Status})
			continue
		}
		for _, instance := range result.Instances {
			address := instance.Address.ToDisplay
			if address == "" {
				address = result.Address.ToDisplay
			}
			checks = append(checks, displayedCheck{address: address, status: instance.Status, problems: instance.Problems})
		}
	}
	sort.Slice(checks, func(i, j int) bool {
		if checks[i].status != checks[j].status {
			weight := map[string]int{"error": 0, "fail": 1, "unknown": 2, "pass": 3}
			return weight[checks[i].status] < weight[checks[j].status]
		}
		return checks[i].address < checks[j].address
	})
	return checks
}

func (m PlanModel) renderDeferredChanges(body *strings.Builder) {
	limit := min(6, len(m.deferred))
	for _, deferred := range m.deferred[:limit] {
		address := "Deferred resource"
		if deferred.ResourceChange != nil && deferred.ResourceChange.Address != "" {
			address = deferred.ResourceChange.Address
		}
		body.WriteString("\n     ")
		body.WriteString(m.theme.Replace.Render(m.icons.Running + " " + address))
		if deferred.Reason != "" {
			body.WriteString("\n       ")
			body.WriteString(m.theme.Muted.Render(strings.ReplaceAll(deferred.Reason, "_", " ")))
		}
	}
	if len(m.deferred) > limit {
		body.WriteString(m.theme.Muted.Render(fmt.Sprintf("\n       … and %d more", len(m.deferred)-limit)))
	}
}

func (m PlanModel) renderReviewFooter(body *strings.Builder) {
	if !m.interactive || (m.viewMode == "summary" && !m.hasReviewContent()) {
		return
	}
	body.WriteString("\n\n ")
	footer := "w warnings   l logs"
	if len(m.changes)+len(m.drift) > 0 {
		footer = "↑/↓ navigate   enter inspect   / filter   " + footer
	}
	if m.viewMode != "summary" {
		footer = "esc back   " + footer
	}
	if m.viewMode == "detail" {
		footer = "←/→ values   " + footer
	}
	if m.applyMode && m.applyable && m.hasApplicableChanges() {
		footer += "   ctrl+a apply"
	} else if m.applyMode {
		footer += "   apply unavailable"
	}
	footer += "   q close"
	body.WriteString(m.theme.Muted.Render(wrapFooter(footer, m.width-2)))
}

func wrapFooter(footer string, width int) string {
	if width <= 0 || lipgloss.Width(footer) <= width {
		return footer
	}
	groups := strings.Split(footer, "   ")
	lines := []string{groups[0]}
	for _, group := range groups[1:] {
		candidate := lines[len(lines)-1] + "   " + group
		if lipgloss.Width(candidate) <= width {
			lines[len(lines)-1] = candidate
		} else {
			lines = append(lines, group)
		}
	}
	return strings.Join(lines, "\n ")
}

func (m PlanModel) hasApplicableChanges() bool {
	return len(m.changes) > 0 || len(m.outputChanges) > 0 || len(m.actionInvocations) > 0
}

func (m PlanModel) hasReviewContent() bool {
	return len(m.changes)+len(m.drift)+len(m.outputChanges)+len(m.deferred)+len(m.actionInvocations)+len(m.checks) > 0 || (m.planComplete != nil && !*m.planComplete)
}

func (m PlanModel) hasPlanCaveats() bool {
	if m.planComplete != nil && !*m.planComplete {
		return true
	}
	for _, check := range flattenChecks(m.checks) {
		if check.status != "pass" {
			return true
		}
	}
	return false
}

func (m PlanModel) renderChange(change terraformjson.Change) string {
	label := strings.ToUpper(actionLabel(change.Action))
	icon, style := m.changeAppearance(change.Action)
	return style.Render(fmt.Sprintf("%s %-7s", icon, label)) + "  " + change.Resource.Address
}

func (m PlanModel) renderChangeSummary(change terraformjson.Change) string {
	icon, style := m.changeAppearance(change.Action)
	return style.Render(icon) + " " + change.Resource.Address
}

func (m PlanModel) renderChangeLegend(changes []terraformjson.Change) string {
	seen := make(map[string]bool)
	var parts []string
	for _, change := range sortedChanges(changes) {
		if seen[change.Action] {
			continue
		}
		seen[change.Action] = true
		icon, style := m.changeAppearance(change.Action)
		parts = append(parts, style.Render(icon+" "+strings.ToUpper(actionLabel(change.Action))))
	}
	return m.theme.Muted.Render("Key  ") + strings.Join(parts, m.theme.Muted.Render("  ·  "))
}

func actionLabel(action string) string {
	switch action {
	case "delete":
		return "destroy"
	case "unknown":
		return "unfamiliar"
	}
	return action
}

var filterableActions = []string{"create", "update", "replace", "delete", "move", "import", "forget"}

func (m PlanModel) hasSelectedActions() bool {
	for _, selected := range m.filterActions {
		if selected {
			return true
		}
	}
	return false
}

func (m PlanModel) matchesSelectedActions(change terraformjson.Change) bool {
	return !m.hasSelectedActions() || m.filterActions[change.Action]
}

func (m PlanModel) renderActionCheckboxes() string {
	line := "Status"
	lines := []string{}
	for index, action := range filterableActions {
		mark := " "
		if m.filterActions[action] {
			mark = "x"
		}
		label := fmt.Sprintf("[%s] %s", mark, actionLabel(action))
		if m.filterStatusFocus && index == m.filterActionCursor {
			label = m.theme.Title.Render("› " + label)
		} else {
			label = m.theme.Muted.Render("  " + label)
		}
		candidate := line + "  " + label
		if m.width > 0 && lipgloss.Width(candidate) > m.width-3 && line != "Status" {
			lines = append(lines, line)
			line = "   " + label
		} else {
			line = candidate
		}
	}
	lines = append(lines, line)
	return strings.Join(lines, "\n   ")
}

func matchesChangeFilter(change terraformjson.Change, query string) bool {
	if query == "" {
		return true
	}
	action := strings.ToLower(actionLabel(change.Action))
	haystack := strings.ToLower(strings.Join([]string{
		change.Resource.Address,
		change.Resource.Type,
		change.Action,
		action,
	}, " "))
	for _, term := range strings.Fields(query) {
		if value, explicit := strings.CutPrefix(term, "status:"); explicit {
			if value == "" || !strings.Contains(action, value) {
				return false
			}
			continue
		}
		if value, explicit := strings.CutPrefix(term, "action:"); explicit {
			if value == "" || !strings.Contains(action, value) {
				return false
			}
			continue
		}
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func (m PlanModel) changeAppearance(action string) (string, lipgloss.Style) {
	icon := m.icons.Update
	style := m.theme.Update
	switch action {
	case "create":
		icon, style = m.icons.Create, m.theme.Create
	case "replace":
		icon, style = m.icons.Replace, m.theme.Replace
	case "delete":
		icon, style = m.icons.Destroy, m.theme.Destroy
	case "forget":
		icon, style = m.icons.Destroy, m.theme.Destroy
	case "import":
		icon, style = m.icons.Create, m.theme.Create
	case "move":
		icon, style = m.icons.Update, m.theme.Update
	case "unknown":
		icon, style = m.icons.Warning, m.theme.Replace
	}
	return icon, style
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
	sort.Slice(groups, func(i, j int) bool {
		left, right := groups[i], groups[j]
		if left.diagnostic.Severity != right.diagnostic.Severity {
			return diagnosticSeverityWeight(left.diagnostic.Severity) < diagnosticSeverityWeight(right.diagnostic.Severity)
		}
		if left.diagnostic.Summary != right.diagnostic.Summary {
			return left.diagnostic.Summary < right.diagnostic.Summary
		}
		if left.diagnostic.Detail != right.diagnostic.Detail {
			return left.diagnostic.Detail < right.diagnostic.Detail
		}
		return diagnosticContext(left) < diagnosticContext(right)
	})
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
		body.WriteString("\n\n     ")
		if group.diagnostic.Severity == "error" {
			body.WriteString(m.theme.Failure.Render(m.icons.Failure + " "))
		} else {
			body.WriteString(m.theme.Replace.Render(m.icons.Warning + " "))
		}
		body.WriteString(group.diagnostic.Summary)
		if group.count > 1 {
			body.WriteString(m.theme.Muted.Render(fmt.Sprintf("  ×%d", group.count)))
		}
		if context := diagnosticContext(group); context != "" {
			body.WriteString("\n       ")
			body.WriteString(m.theme.Update.Render(context))
		}
		if group.diagnostic.Detail != "" {
			body.WriteString("\n       ")
			body.WriteString(m.theme.Muted.Render(firstLine(group.diagnostic.Detail)))
		}
	}
}

func diagnosticSeverityWeight(severity string) int {
	switch severity {
	case "error":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

func sortedChanges(changes []terraformjson.Change) []terraformjson.Change {
	result := append([]terraformjson.Change(nil), changes...)
	weight := map[string]int{"replace": 0, "delete": 1, "forget": 2, "update": 3, "move": 4, "import": 5, "create": 6, "read": 7, "noop": 8}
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

func importID(importing *terraformjson.Importing) string {
	if importing == nil {
		return ""
	}
	if importing.Unknown {
		return "(known after apply)"
	}
	return importing.ID
}

func actionReasonLabel(reason string) string {
	labels := map[string]string{
		"replace_because_cannot_update": "replacement required by changed attributes",
		"replace_because_tainted":       "replacement required because the resource is tainted",
		"replace_by_request":            "replacement explicitly requested",
		"replace_by_triggers":           "replacement triggered by another change",
	}
	if label := labels[reason]; label != "" {
		return label
	}
	return strings.ReplaceAll(reason, "_", " ")
}

func replacePathLabels(paths []any) []string {
	labels := make([]string, 0, len(paths))
	for _, rawPath := range paths {
		steps, ok := rawPath.([]any)
		if !ok {
			continue
		}
		var label strings.Builder
		for _, step := range steps {
			switch value := step.(type) {
			case string:
				if label.Len() > 0 {
					label.WriteString(".")
				}
				label.WriteString(value)
			case json.Number:
				fmt.Fprintf(&label, "[%s]", value)
			case float64:
				fmt.Fprintf(&label, "[%g]", value)
			}
		}
		if label.Len() > 0 {
			labels = append(labels, label.String())
		}
	}
	return labels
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
