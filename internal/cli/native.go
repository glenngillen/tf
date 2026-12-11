// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"tf/internal/config"
	tfui "tf/internal/ui"
)

func runIcons(opts options, stdin io.Reader, stdout io.Writer) error {
	requested := opts.icons
	resolved := resolveIcons(requested)
	path, _ := config.Path()

	fmt.Fprintln(stdout, tfui.DefaultTheme().Title.Render("tf icon check"))
	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "  Requested  %s\n", requested)
	fmt.Fprintf(stdout, "  Source     %s\n", opts.iconSource)
	fmt.Fprintf(stdout, "  Resolved   %s\n", resolved)
	if path != "" {
		fmt.Fprintf(stdout, "  Config     %s\n", path)
	}
	fmt.Fprintln(stdout)
	writeIconRow(stdout, "Nerd Font", tfui.IconTheme("nerd"))
	writeIconRow(stdout, "Unicode", tfui.IconTheme("unicode"))
	writeIconRow(stdout, "ASCII", tfui.IconTheme("ascii"))

	if !interactiveIO(stdin, stdout) {
		fmt.Fprintln(stdout, "\nRun this command in an interactive terminal to confirm the Nerd Font preview.")
		return nil
	}

	fmt.Fprintln(stdout, "\nDo all icons in the Nerd Font row render correctly?")
	fmt.Fprint(stdout, "  [y] Save Nerd Font  [n] Use Unicode  [q] Keep current: ")
	answer, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return fmt.Errorf("read icon confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		opts.config.Icons = config.IconConfig{Mode: "nerd", Verified: true}
		if err := config.Save(opts.config); err != nil {
			return err
		}
		fmt.Fprintln(stdout, tfui.DefaultTheme().Success.Render("\n✓ Nerd Font icons confirmed and saved."))
	case "n", "no":
		opts.config.Icons = config.IconConfig{Mode: "unicode", Verified: true}
		if err := config.Save(opts.config); err != nil {
			return err
		}
		fmt.Fprintln(stdout, tfui.DefaultTheme().Success.Render("\n✓ Unicode fallback saved."))
		if opts.iconSource == "TF_ICONS" {
			fmt.Fprintln(stdout, tfui.DefaultTheme().Replace.Render("  TF_ICONS still overrides the saved fallback; unset it to use Unicode."))
		}
	default:
		fmt.Fprintln(stdout, "\nNo changes made.")
	}
	return nil
}

func runDoctor(opts options, stdout io.Writer) error {
	path, pathErr := config.Path()
	enginePath, engineErr := exec.LookPath(opts.engine)
	resolved := resolveIcons(opts.icons)
	verification := "not required"
	if resolved == "nerd" {
		if opts.iconsVerified {
			verification = "confirmed"
		} else {
			verification = "visual confirmation required (run `tf icons`)"
		}
	}

	theme := tfui.DefaultTheme()
	fmt.Fprintln(stdout, theme.Title.Render("tf doctor"))
	fmt.Fprintln(stdout, "\nIcons")
	fmt.Fprintf(stdout, "  requested     %s\n", opts.icons)
	fmt.Fprintf(stdout, "  source        %s\n", opts.iconSource)
	fmt.Fprintf(stdout, "  resolved      %s\n", resolved)
	fmt.Fprintf(stdout, "  verification  %s\n", verification)
	fmt.Fprintln(stdout, "\nEngine")
	fmt.Fprintf(stdout, "  requested     %s\n", opts.engine)
	if engineErr != nil {
		fmt.Fprintf(stdout, "  executable    %s\n", theme.Failure.Render("not found"))
	} else {
		fmt.Fprintf(stdout, "  executable    %s\n", enginePath)
	}
	fmt.Fprintln(stdout, "\nTerminal")
	fmt.Fprintf(stdout, "  interactive   %t\n", writerIsTerminal(stdout))
	fmt.Fprintf(stdout, "  TERM          %s\n", valueOr(os.Getenv("TERM"), "not set"))
	fmt.Fprintf(stdout, "  COLORTERM     %s\n", valueOr(os.Getenv("COLORTERM"), "not set"))
	fmt.Fprintln(stdout, "\nConfiguration")
	if pathErr != nil {
		fmt.Fprintf(stdout, "  path          %s\n", pathErr)
	} else {
		fmt.Fprintf(stdout, "  path          %s\n", path)
	}
	return nil
}

func writeIconRow(w io.Writer, label string, icons tfui.Icons) {
	labelStyle := lipgloss.NewStyle().Width(11).Foreground(lipgloss.Color("#778099"))
	fmt.Fprintf(w, "  %s  %s Create  %s Update  %s Replace  %s Destroy\n", labelStyle.Render(label), icons.Create, icons.Update, icons.Replace, icons.Destroy)
	fmt.Fprintf(w, "  %s  %s Running %s Success %s Failure %s Warning %s Alert\n", labelStyle.Render(""), icons.Running, icons.Success, icons.Failure, icons.Warning, icons.Alert)
}

func resolveIcons(requested string) string {
	if requested == "auto" {
		return "unicode"
	}
	return requested
}

func interactiveIO(stdin io.Reader, stdout io.Writer) bool {
	input, inputOK := stdin.(*os.File)
	return inputOK && term.IsTerminal(int(input.Fd())) && writerIsTerminal(stdout)
}

func writerIsTerminal(stdout io.Writer) bool {
	output, ok := stdout.(*os.File)
	return ok && term.IsTerminal(int(output.Fd()))
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
