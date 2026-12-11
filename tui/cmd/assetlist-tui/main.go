// Command assetlist-tui is the inventory's terminal interface. The inventory
// command dispatches it as `assetlist tui`; it is also usable on its own when
// the inventory command is on PATH.
package main

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/astr4liteEx/chainkit/record"
	"github.com/astr4liteEx/chainkit/term"

	shared "github.com/astr4liteEx/chainkit/tui"

	tui "github.com/astr4liteEx/assetlist/tui"
)

var version = "dev" // stamped by the shared release script

// versionFlag prints the one identity --describe reports.

func main() {
	if has(os.Args[1:], "--describe") {
		describe()
		return
	}
	if has(os.Args[1:], "--version") {
		fmt.Fprintln(os.Stdout, version)
		return
	}
	fs := flag.NewFlagSet("assetlist-tui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	file := fs.String("file", "", "The inventory; an explicit --file wins over $ASSETLIST_FILE, then ./assetlist.jsonl")
	theme := fs.String("theme", envOr("ASSETLIST_THEME", "charm"), "Theme: charm, terminal or light, or themes/<name>.yaml")
	bin := fs.String("assetlist", tui.BinFromEnv(os.Getenv), "The inventory command to run")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: assetlist-tui [flags]\n\nRuns as `assetlist tui` when assetlist-tui is on PATH.\nA global `assetlist --file PATH tui` is carried here as the TUI's --file;\nan explicit --file after `tui` wins.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		os.Exit(2)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "assetlist-tui: takes no arguments, got %s\n", strings.Join(fs.Args(), " "))
		os.Exit(2)
	}
	filePath := tui.ResolveFile(*file, os.Getenv)
	inventory, err := tui.ResolveBin(*bin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "assetlist-tui: cannot run the inventory command: %v\n", err)
		os.Exit(2)
	}
	if !term.IsTerminal(os.Stdin) || !term.IsTerminal(os.Stdout) {
		fmt.Fprintln(os.Stderr, "assetlist-tui needs a terminal; run `assetlist tui` from one")
		os.Exit(2)
	}

	look, problems := shared.ThemeByName(*theme, configDir(), shared.ProfileFromEnv(os.Getenv))
	app := tui.New(tui.Client{Bin: inventory, File: filePath}, look)
	app.SetFile(filePath)
	app.SetClip(os.Stdout)
	if len(problems) > 0 {
		app.Note("theme: " + strings.Join(problems, "; "))
	}
	program := tea.NewProgram(app, tea.WithContext(context.Background()))
	if _, err := program.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "assetlist-tui: %v\n", err)
		os.Exit(1)
	}
}

// describe answers the extension protocol's --describe with one JSON line.
func describe() {
	if err := describeTo(os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "assetlist-tui: describe: %v\n", err)
		os.Exit(1)
	}
}

func describeTo(w io.Writer) error {
	d := record.Description{
		Summary: "Inspect and verify the inventory in a terminal",
		Usage:   "assetlist tui [--file path] [--theme name]",
		Version: version,
		Requires: jsontext.Value(`{"schema_versions":{` +
			`"inventory-asset":{"min":1,"max":1},` +
			`"inventory-component":{"min":1,"max":1},` +
			`"inventory-service":{"min":1,"max":1},` +
			`"inventory-observation":{"min":1,"max":1},` +
			`"inventory-assessment":{"min":1,"max":1},` +
			`"inventory-scan":{"min":1,"max":1},` +
			`"inventory-summary":{"min":1,"max":1}}}`),
	}
	return record.Emit(w, d)
}

func has(args []string, want string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == want {
			return true
		}
	}
	return false
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func configDir() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "assetlist")
	}
	return ""
}
