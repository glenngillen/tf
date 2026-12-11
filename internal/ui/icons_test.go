// SPDX-License-Identifier: GPL-3.0-only

package ui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestIconThemesHaveStateFallbacks(t *testing.T) {
	for _, name := range []string{"nerd", "unicode", "ascii"} {
		icons := IconTheme(name)
		if icons.Create == "" || icons.Replace == "" || icons.Success == "" || icons.Failure == "" || icons.Alert == "" {
			t.Fatalf("theme %q is incomplete: %#v", name, icons)
		}
	}
}

func TestPolishedStateIconsShareTerminalWidth(t *testing.T) {
	for _, name := range []string{"nerd", "unicode"} {
		icons := IconTheme(name)
		for label, icon := range map[string]string{
			"success": icons.Success,
			"failure": icons.Failure,
			"warning": icons.Warning,
			"alert":   icons.Alert,
		} {
			if width := lipgloss.Width(icon); width != 2 {
				t.Fatalf("%s %s icon %q has terminal width %d, want 2", name, label, icon, width)
			}
		}
	}
}
