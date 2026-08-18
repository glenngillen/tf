// SPDX-License-Identifier: GPL-3.0-only

package ui

import "github.com/charmbracelet/lipgloss"

type Theme struct {
	Create  lipgloss.Style
	Update  lipgloss.Style
	Replace lipgloss.Style
	Destroy lipgloss.Style
	Success lipgloss.Style
	Failure lipgloss.Style
	Muted   lipgloss.Style
	Title   lipgloss.Style
}

func DefaultTheme() Theme {
	return Theme{
		Create:  lipgloss.NewStyle().Foreground(lipgloss.Color("#69E6A6")),
		Update:  lipgloss.NewStyle().Foreground(lipgloss.Color("#65B8FF")),
		Replace: lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454")).Bold(true),
		Destroy: lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B81")).Bold(true),
		Success: lipgloss.NewStyle().Foreground(lipgloss.Color("#69E6A6")),
		Failure: lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6B81")).Bold(true),
		Muted:   lipgloss.NewStyle().Foreground(lipgloss.Color("#778099")),
		Title:   lipgloss.NewStyle().Foreground(lipgloss.Color("#C6A0FF")).Bold(true),
	}
}
