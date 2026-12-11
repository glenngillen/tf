// SPDX-License-Identifier: GPL-3.0-only

package ui

type Icons struct {
	Create  string
	Update  string
	Replace string
	Destroy string
	Running string
	Success string
	Failure string
	Warning string
	Alert   string
	Module  string
	Inspect string
}

func IconTheme(name string) Icons {
	switch name {
	case "nerd":
		return Icons{Create: "󰐕", Update: "󰏫", Replace: "󰑕", Destroy: "󰆴", Running: "󰔟", Success: "✅", Failure: "❌", Warning: "⚠️", Alert: "🚨", Module: "󰆧", Inspect: "󰈈"}
	case "ascii":
		return Icons{Create: "+", Update: "~", Replace: "+/-", Destroy: "-", Running: "*", Success: "ok", Failure: "x", Warning: "!", Alert: "!!", Module: "m", Inspect: ">"}
	default:
		return Icons{Create: "＋", Update: "∼", Replace: "±", Destroy: "−", Running: "◌", Success: "✅", Failure: "❌", Warning: "⚠️", Alert: "🚨", Module: "◆", Inspect: "›"}
	}
}
