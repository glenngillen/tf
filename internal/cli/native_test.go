// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestIconsShowsAllFallbackLevels(t *testing.T) {
	t.Setenv("TF_CONFIG_FILE", t.TempDir()+"/config.json")
	t.Setenv("TF_ICONS", "nerd")
	opts, _, err := parseOptions([]string{"icons"})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runIcons(opts, strings.NewReader(""), &output); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Requested  nerd", "Source     TF_ICONS", "Nerd Font", "Unicode", "ASCII", "interactive"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("icon output missing %q:\n%s", expected, output.String())
		}
	}
}

func TestDoctorReportsUnverifiedNerdFont(t *testing.T) {
	t.Setenv("TF_CONFIG_FILE", t.TempDir()+"/config.json")
	t.Setenv("TF_ICONS", "nerd")
	opts, _, err := parseOptions([]string{"doctor"})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runDoctor(opts, &output); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"requested     nerd", "source        TF_ICONS", "visual confirmation required"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("doctor output missing %q:\n%s", expected, output.String())
		}
	}
}
