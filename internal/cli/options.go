// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"
	"strings"

	"tf/internal/config"
)

type options struct {
	engine        string
	ui            string
	icons         string
	iconSource    string
	iconsVerified bool
	showVersion   bool
	config        config.Config
}

func defaultOptions() (options, error) {
	cfg, err := config.Load()
	if err != nil {
		return options{}, err
	}
	iconMode := "auto"
	iconSource := "default"
	verified := false
	if cfg.Icons.Mode != "" {
		iconMode = cfg.Icons.Mode
		iconSource = "config"
		verified = cfg.Icons.Verified
	}
	if value := os.Getenv("TF_ICONS"); value != "" {
		iconMode = value
		iconSource = "TF_ICONS"
	}
	return options{
		engine:        envOr("TF_ENGINE", "terraform"),
		ui:            envOr("TF_UI", "auto"),
		icons:         iconMode,
		iconSource:    iconSource,
		iconsVerified: verified && iconMode == cfg.Icons.Mode,
		config:        cfg,
	}, nil
}

// parseOptions consumes only tf's leading options. Everything after the first
// non-option is passed to the engine byte-for-byte as separate arguments.
func parseOptions(args []string) (options, []string, error) {
	opts, err := defaultOptions()
	if err != nil {
		return options{}, args, err
	}
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return opts, args[1:], nil
		}
		if !strings.HasPrefix(arg, "--") {
			break
		}
		if arg == "--tf-version" {
			opts.showVersion = true
			args = args[1:]
			continue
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
			opts.iconSource = "--icons"
			opts.iconsVerified = opts.config.Icons.Verified && value == opts.config.Icons.Mode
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
