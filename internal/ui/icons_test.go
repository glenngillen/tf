// SPDX-License-Identifier: GPL-3.0-only

package ui

import "testing"

func TestIconThemesHaveStateFallbacks(t *testing.T) {
	for _, name := range []string{"nerd", "unicode", "ascii"} {
		icons := IconTheme(name)
		if icons.Create == "" || icons.Replace == "" || icons.Success == "" || icons.Failure == "" {
			t.Fatalf("theme %q is incomplete: %#v", name, icons)
		}
	}
}
