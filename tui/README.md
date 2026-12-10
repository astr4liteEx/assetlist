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

## Spaces and keys

The redesign replaces the four-view shell with three spaces. The first slice
implements **Review** in full. **Inventory** and **Report** are placeholders:
Inventory keeps the old Assets and Components lists behind one space, and
Report keeps the old read-only report list and detail. The merged Inventory
browser and the table-first Report are later slices; the placeholder header
says so.

| Space | Key | Shows |
| --- | --- | --- |
| Review | `1` (default) | a full-width, grouped to-do queue: component, product/version, target/host, status/reason, coverage and updated |
| Inventory | `2` | temporary: old Assets (`[`) and Components (`]`) views with their detail panels |
| Report | `3` | temporary: the old verified `inventory-summary` list and read-only report detail |

Review has no permanent preview. `enter` or a double click opens the
inspector on demand: Decision, Evidence (newest first), Conflicts,
Assessment and Related records. A wide terminal docks it at the right, a
medium one puts it below the table, and a narrow one gives it the whole
screen. `i` toggles it, `tab` moves between table and inspector, `[`/`]`
walk its sections, and `esc` closes it. The table keeps full width while the
inspector is closed.

Review groups rows by reason: unverified, conflict, stale, not seen and
rejected/other. Its header carries coverage counts and the current sort. The
table sorts by severity then oldest update by default; `o` opens the sort
picker, header clicks toggle a column, and `left`/`right` fold a group.
`f` accepts `state:`, `type:`, `severity:`, `reason:`, `target:`, `site:`,
`product:`, `coverage:`, `seen:<date`, `has:conflict`, `has:cve`,
`is:stale`, `is:not-seen` and `is:unverified`, plus bare words. `/` is quick
search (`n`/`N` move, `ctrl-f` clears both). Filtering is client-side over
loaded records; no new command is run.

`space` or `x` marks a row, `V` selects every visible row, a shift-click
selects a range, and `esc` clears the selection. `v` and `r` decide the
marked rows, or the cursor row when none are marked; a bulk action asks once
and the confirmation lists the exact identities and revisions it will use.
Every change runs the inventory command; a failed bulk command stops at the
failure, names how many succeeded, keeps the old table, shows the command's
stderr in an inline banner and refreshes.

| Key | Action |
| --- | --- |
| `v` | verify the selected components; ask a note, and confirm a bulk decision |
| `s` | correct the version and verify one component |
| `r` | reject the selected components; ask a note, and confirm a bulk decision |
| `e` | add or edit the selected record's note |
| `space`, `x` | mark or unmark a row |
| `V` | select every visible Review row |
| `a` | open the contextual action menu |
| `f` | filter by field; `ctrl-f` clears filter and search |
| `/` | quick search; `n`/`N` move between rows |
| `o` | sort the Review queue |
| `i`, `enter` | open or close the inspector |
| `[`, `]` | previous or next inspector section |
| `left`, `right` | fold or unfold the cursor's group |
| `n` | add by hand (Inventory placeholder only) |
| `m` | merge the selected asset into another (Inventory assets) |
| `S` | split components from the selected asset (Inventory assets) |
| `ctrl-p` | open the command palette |
| `ctrl-r` | read the inventory again |
| `1`-`3` | switch space |

Every change goes through an inventory command. A command failure keeps the
old table, shows the command and its stderr in an inline banner, and
`ctrl-r` retries. Keyboard and mouse help are both in `?`: click selects,
double-click inspects, shift-click selects a range, the wheel scrolls and a
header click sorts. An empty or filtered-empty Review says what it means;
an empty inventory and a large one both scroll.

## Tests

```sh
go test ./...
```

The tests are headless: a fake runner records the exact commands, and
`testdata/*.golden` pin Review, the two Inventory placeholders, the Report
placeholder, the on-demand inspector, the sort/filter/selection states and
the form and inline error states. `testdata/summary.jsonl` is the report rows the fake runner returns;
the tests cover the six columns, filtering, an empty and a large report, a
refused or malformed summary, refresh and read-only actions. No test needs a
terminal or tmux; step 9.3 owns the terminal captures.

The module needs the two local replaces `../../chainkit` and
`../../chainkit/tui` because both are being rebuilt beside it.

## Captures

`scripts/capture_tmux.py` drives the interface in a private tmux server with
the hand-written [testdata/store.jsonl](testdata/store.jsonl) copied to a
temporary 0600 inventory. The fixture carries two assessments, so the
temporary Report capture still shows real `inventory summary` rows. It builds
both commands in a temporary directory, shows the Review groups, inspector,
field filter, selection, bulk confirmation and note form, the temporary
Inventory placeholders, the Report, keyboard and mouse help, the palette and
the missing-inventory error, and writes plain text screenshots to
[docs/captures/](docs/captures/). It fails if either fixture changes, if an
overlay cannot be left, if a session survives, or if a process remains:

```sh
# from the inventory repository root
../../refactor/box/run tui/scripts/capture_tmux.py
```

The captures use `--theme terminal`, `NO_COLOR=1` and a fixed 110x34 pane so
they are stable text. The Review states come first, then the temporary
Inventory and Report placeholders, help and the error. `scripts/check.sh` runs only the script's `--help`, so the
terminal pass stays an explicit step.
