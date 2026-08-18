// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"
	"strings"
)

type options struct {
	engine string
	ui     string
	icons  string
}

func defaultOptions() options {
	return options{
		engine: envOr("TF_ENGINE", "terraform"),
		ui:     envOr("TF_UI", "auto"),
		icons:  envOr("TF_ICONS", "auto"),
	}
}

// parseOptions consumes only tf's leading options. Everything after the first
// non-option is passed to the engine byte-for-byte as separate arguments.
func parseOptions(args []string) (options, []string, error) {
	opts := defaultOptions()
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return opts, args[1:], nil
		}
		if !strings.HasPrefix(arg, "--") {
			break
		}

		name, value, found := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !found || value == "" {
			break
		}
		switch name {
		case "engine":
			opts.engine = value
		case "ui":
			opts.ui = value
		case "icons":
			opts.icons = value
		default:
			return opts, args, fmt.Errorf("unknown tf option %q (place engine options after the subcommand)", arg)
		}
		args = args[1:]
	}

	if opts.engine == "" {
		return opts, args, fmt.Errorf("engine cannot be empty")
	}
	if !oneOf(opts.ui, "auto", "enhanced", "plain", "raw") {
		return opts, args, fmt.Errorf("invalid UI mode %q", opts.ui)
	}
	if !oneOf(opts.icons, "auto", "nerd", "unicode", "ascii") {
		return opts, args, fmt.Errorf("invalid icon mode %q", opts.icons)
	}
	return opts, args, nil
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
