# inventory/tui

The inventory's terminal interface. It is a separate Go module
(`github.com/astr4liteEx/inventory/tui`) because it draws with Bubble Tea and
`chainkit/tui`, while the `inventory` command stays small.

It reads only through the inventory's public commands (`component get`,
`asset get`, `list --kind ...`, `summary`) and changes the file only by
running its commands (`component verify|reject|add`, `asset add|merge|split`).
A change
names the record revision it read with `--if-rev`, so a record edited in
another terminal is not decided by mistake. It never opens the inventory
file.

## Build and run

```sh
go build -o ../../bin/inventory-tui ./cmd/inventory-tui
# from the inventory repository, with an absolute bin directory on PATH:
PATH="$PWD/../bin:$PATH" inventory tui
# or standalone:
../bin/inventory-tui --file ./inventory.jsonl --theme terminal
```

`inventory tui` uses the extension protocol: the host finds
`inventory-tui` on `PATH`, reads its `--describe` answer and passes
`INVENTORY_BIN`, `INVENTORY_FILE` and the global flags through.

Flags: `--file` (defaults to `$INVENTORY_FILE` or `./inventory.jsonl`),
`--theme` (`charm`, `terminal`, `light`, or a file under
`$XDG_CONFIG_HOME/inventory/themes/`), and `--inventory` (the command to run,
defaults to `$INVENTORY_BIN` or `inventory` on `PATH`). At startup it resolves
that command to an absolute executable path, so a relative `PATH` entry and a
path containing spaces both work; if it cannot be found or executed, the TUI
prints a clear error and exits before drawing. Colour follows `NO_COLOR`, `TERM`
and `COLORTERM` as the command line does.

## Views and keys

| View | Key | Shows |
| --- | --- | --- |
| To do | `1` | components the command's review says need a person |
| Assets | `2` | assets, with their components and services on the right |
| Components | `3` | every component with its computed identity and state |
| Report | `4` | the verified `inventory-summary` rows: software, version, CVEs, unsupported, EoL date and affected assets |

The right side always follows the selected row. `enter` expands it, `esc`
leaves it. `tab` moves between the list and the detail. `j`/`k`, arrows, `g`
and `G` move; the detail scrolls when it has focus. `/` opens the command
palette, `?` lists every key, `y` copies the detail and `Y` the row's ID via
OSC 52, and `q` quits.

Report rows are read-only: they come from `inventory summary` with its
verified-only default, and the view never selects components, edits a note,
adds by hand or changes a decision. The six columns are drawn in full on the
right; the list
shows the product, version, worst CVE severity, unsupported answer, EoL date
and asset count, and `f` searches all of them, including hostnames. `ctrl-r`
runs the reads again. A failed summary is shown in the view and keeps the
other three views usable.

| Key | Action |
| --- | --- |
| `v` | verify the selected components; asks a note and, for several, asks first |
| `s` | correct the version and verify one component |
| `r` | reject the selected components; asks a note and, for several, asks first |
| `n` | add an asset or a component by hand; hand additions are verified by default |
| `e` | add or edit the selected record's note |
| `m` | merge the selected asset into another (Assets view) |
| `S` | split components from the selected asset (Assets view) |
| `space` | mark or unmark a component for a bulk action |
| `f` | filter this view; `ctrl-f` clears the filter |
| `ctrl-r` | read the inventory again |
| `1`-`4` | switch view |

Every change goes through an inventory command. The interface shows the
command's own stderr when it fails, keeps the old view, and refreshes after
the attempt. An empty inventory and a large one both scroll; the detail
shows a component's sightings, conflicts, decision and note, and an asset's
components and services.

## Tests

```sh
go test ./...
```

The tests are headless: a fake runner records the exact commands, and
`testdata/*.golden` pin the four views and the form, inspect and error
states. `testdata/summary.jsonl` is the report rows the fake runner returns;
the tests cover the six columns, filtering, an empty and a large report, a
refused or malformed summary, refresh and read-only actions. No test needs a
terminal or tmux; step 9.3 owns the terminal captures.

The module needs the two local replaces `../../chainkit` and
`../../chainkit/tui` because both are being rebuilt beside it.

## Captures

`scripts/capture_tmux.py` drives the interface in a private tmux server with
the hand-written [testdata/store.jsonl](testdata/store.jsonl) copied to a
temporary 0600 inventory. The fixture carries two assessments, so the Report
capture is the real `inventory summary` output rather than a placeholder. It
builds both commands in a temporary directory,
loads every view, opens the inspect, filter, help, palette and verify states,
checks the missing-inventory error, and writes plain text screenshots to
[docs/captures/](docs/captures/). It fails if either fixture changes, if an
overlay cannot be left, if a session survives, or if a process remains:

```sh
# from the inventory repository root
../../refactor/box/run tui/scripts/capture_tmux.py
```

The captures use `--theme terminal`, `NO_COLOR=1` and a fixed 110x34 pane so
they are stable text. The four views come first; later files show key states
and the error. `scripts/check.sh` runs only the script's `--help`, so the
terminal pass stays an explicit step.
