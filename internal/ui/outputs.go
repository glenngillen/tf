// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"tf/internal/terraformjson"
)

func renderOutputs(body *strings.Builder, outputs map[string]terraformjson.OutputValue, theme Theme, width int) {
	if len(outputs) == 0 {
		return
	}
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	body.WriteString("\n\n ")
	body.WriteString(theme.Title.Render(fmt.Sprintf("Outputs (%d)", len(names))))
	for _, name := range names {
		output := outputs[name]
		value := "(sensitive)"
		if !output.Sensitive {
			value = formatOutputValue(output.Value)
		}
		available := max(24, width-lipgloss.Width(name)-8)
		value = truncateRight(value, available)
		body.WriteString("\n     ")
		body.WriteString(theme.Update.Render(name))
		body.WriteString(theme.Muted.Render(" = "))
		if output.Sensitive {
			body.WriteString(theme.Replace.Render(value))
		} else {
			body.WriteString(value)
		}
	}
}

func renderOutputChanges(body *strings.Builder, outputs map[string]terraformjson.DetailedChange, theme Theme, icons Icons, width int) {
	if len(outputs) == 0 {
		return
	}
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	if strings.HasSuffix(body.String(), "\n\n") {
		body.WriteString(" ")
	} else {
		body.WriteString("\n\n ")
	}
	body.WriteString(theme.Title.Render(fmt.Sprintf("Output changes  ·  %d", len(names))))
	for _, name := range names {
		change := outputs[name]
		lines := terraformjson.Diff(terraformjson.ResourceChange{Change: change})
		body.WriteString("\n     ")
		body.WriteString(theme.Update.Render(icons.Update + " " + name))
		if len(lines) == 1 {
			line := lines[0]
			value := line.Before + " → " + line.After
			if line.Kind == "create" {
				value = line.After
			} else if line.Kind == "delete" {
				value = line.Before + " → (removed)"
			}
			body.WriteString(theme.Muted.Render("  " + truncateRight(value, max(24, width-lipgloss.Width(name)-10))))
		}
	}
}

func formatOutputValue(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}

func truncateRight(value string, width int) string {
	if lipgloss.Width(value) <= width {
		return value
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(value)
	for len(runes) > 0 && lipgloss.Width(string(runes)+"…") > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}
