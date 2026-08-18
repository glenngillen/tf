// SPDX-License-Identifier: GPL-3.0-only

package cli

import "testing"

func TestParseOptionsStopsAtSubcommand(t *testing.T) {
	opts, args, err := parseOptions([]string{"--engine=tofu", "plan", "--future-flag=value"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.engine != "tofu" {
		t.Fatalf("engine = %q, want tofu", opts.engine)
	}
	if len(args) != 2 || args[0] != "plan" || args[1] != "--future-flag=value" {
		t.Fatalf("engine args were modified: %#v", args)
	}
}

func TestParseOptionsLeavesEngineGlobalFlagsUntouched(t *testing.T) {
	_, args, err := parseOptions([]string{"-chdir=infra", "plan"})
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0] != "-chdir=infra" {
		t.Fatalf("engine args were modified: %#v", args)
	}
}
