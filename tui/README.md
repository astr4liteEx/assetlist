# assetlist/tui

The inventory's terminal interface. It is a separate Go module
(`github.com/astr4liteEx/assetlist/tui`) because it draws with Bubble Tea and
`chainkit/tui`, while the `assetlist` command stays small.

It reads only through the inventory's public commands (`component get`,
`asset get`, `list --kind ...`, `summary`) and changes the file only by
running its commands (`component verify|reject|add|set`, `asset add|set|merge|split`).
A change
names the record revision it read with `--if-rev`, so a record edited in
another terminal is not decided by mistake; merge guards the source, target
and moved component revisions, and split guards the source and moved
components, with repeatable `ID=REV` pairs. A stale guard leaves the inventory
untouched and the command exits 3. The TUI
reads the versioned `component get` view (`view_version: 1`) and refuses a
missing or unknown view version or record schema version. It never opens the
inventory file.

## Build and run

```sh
go build -o ../../bin/assetlist-tui ./cmd/assetlist-tui
# from the inventory repository, with an absolute bin directory on PATH:
PATH="$PWD/../bin:$PATH" assetlist tui
# or standalone:
../bin/assetlist-tui --file ./assetlist.jsonl --theme terminal
```

`assetlist tui` uses the extension protocol: the host finds
`assetlist-tui` on `PATH`, reads its `--describe` answer and passes
`ASSETLIST_BIN`. It is trusted code, like every extension: it runs with your
permissions and no sandbox is claimed. A global `assetlist --file PATH tui`
is carried into the TUI
as its `--file`; `assetlist tui --file PATH` does the same directly. An
explicit `--file` after `tui` wins over the host value, which wins over
`$ASSETLIST_FILE`, then `./assetlist.jsonl`.

Flags: `--file` (the precedence above), `--theme` (`charm`, `terminal`,
`light`, or a file under `$XDG_CONFIG_HOME/assetlist/themes/`), and
`--assetlist` (the command to run, defaults to `$ASSETLIST_BIN` or `assetlist`
on `PATH`). At startup it resolves that command to an absolute executable
path, so a relative `PATH` entry and a path containing spaces both work; if it
cannot be found or executed, the TUI prints a clear error and exits before
drawing. Colour follows `NO_COLOR`, `TERM` and `COLORTERM` as the command line
does.

## Spaces and keys

The redesign replaces the four-view shell with three spaces. **Review** is the
default work queue, **Inventory** is one full-width browser and **Report** is
the full-width six-column summary table.

| Space | Key | Shows |
| --- | --- | --- |
| Review | `1` (default) | a full-width, grouped to-do queue: component, product/version, target/host, status/reason, coverage and updated |
| Inventory | `2` | assets as expandable tree rows, or a flat component root; type filter, search, sort, grouping and coverage |
| Report | `3` | the verified `inventory-summary` rows: Software, Version, CVEs, Unsupported, EoL Date and Affected assets, with state markers |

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
and the confirmation lists the exact identities it will decide, while each
command guards the revision it read with `--if-rev`. Every change runs the
inventory command; a failed bulk command stops at the failure, names how many
succeeded, keeps the old table, shows the command's stderr in an inline banner
and refreshes. A write that could not complete is shown as `nothing was
written (exit 3)`.

Inventory starts on Assets. `,` and `.` switch the root, `left`/`right`
expand or collapse an asset row, and a click on its `▸`/`▾` marker does the
same. An expanded asset shows its components and services as child rows. The
asset's COMPONENTS cell reads total · verified (`v`), unverified (`u`) and
rejected (`r`); COVERAGE counts sightings and calls out components a later
complete scan missed.
`t` cycles the type filter (os, hardware, software, service); the service
filter shows service rows in the component root and service children in the
asset root. `f` filters by `state:`, `type:`, `site:`, `severity:`, `source:`,
`asset:`, `product:`, `coverage:`, `seen:<date`, `has:conflict`, `has:cve`,
`is:stale`, `is:not-seen` and `is:no-coverage`; `/` is quick search. `o`
opens sort, direction and group pickers; `c` opens the coverage sheet with
the record counts, the scans and their coverage. Row markers say `!`
(conflicting sources), `~` (stale assessment) and `∅` (no sightings).
`enter` or a double click opens the on-demand inspector with the same
right/bottom/full-screen placements as Review. Its sections are Decision,
Evidence (newest first), Provenance, Related records and Identity/current
values for a component; coverage, components and services for an asset;
and components and sightings for a service. `[`/`]` walk the sections.

Actions follow the selected record: on an asset (or one of its children)
`m` merges it into a target picked from the other assets and `S` splits selected
components or all of them; both preview the identities, revisions and what
moves or stays. Merge guards the source, target and moved components; split
guards the source and moved components (the new asset has no revision yet). A
changed guard refuses the command with exit 3 and writes nothing.
`n` adds an asset or component, pre-filling the asset when one is in context.
`v`, `s`, `r`, `e` decide components from the component root. Every action
still runs one inventory command after confirmation, and a failure keeps the
old rows.

Report is read-only. Each row is one `inventory-summary` record; the table never
derives report columns, and the row ID survives re-sorting, filtering and a
refresh. The six columns fit by widening or dropping lower-priority support
columns on a narrow terminal. Row markers say `!` (conflicting sources), `~`
(stale assessment), `?` (missing assessment or an unknown support/EoL value)
and `∅` (a later complete scan did not see it); the header counts conflicts,
stale, incomplete, not-seen and
unknown rows. `o` sorts and groups by finding, software, version, CVEs,
support, assessment, coverage or EoL year; `f` filters by `software:`,
`version:`, `finding:`, `cve:`, `severity:`, `unsupported:`, `eol:`, `asset:`,
`status:`, `component:`, `coverage:`, `has:conflict`, `has:cve`, `is:stale`,
`is:incomplete`, `is:unknown`, `is:not-seen` and `is:verified`; `/` is quick
search. The table stays on the command's verified-only default. `a` exposes
explicit scope actions to include unverified, allow stale or missing
assessments, or include not-seen components; each action re-reads the inventory
and `assetlist summary` with that flag and the header names the active scope.

`enter` or a double click opens the on-demand provenance inspector: the six
values and stable ID, verification and decisions, assessment provenance,
components, sources, coverage and not-seen/changed reasons, conflicts,
affected assets and CVE details. `c` copies the six columns as one line, `Y`
copies the stable row ID, and `y` copies the inspector text through
`chainkit/tui` OSC 52. A refused summary, malformed line or warning appears
in an inline strip above the table and the decoded rows stay usable; a failed
base read leaves the old table and names the command.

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
| `o` | sort the Review queue, or sort/group Inventory and Report |
| `i`, `enter` | open or close the inspector |
| `[`, `]` | previous or next inspector section |
| `left`, `right` | fold a group, or expand/collapse an asset in Inventory |
| `,`, `.` | show the assets or the components root in Inventory |
| `t` | cycle the Inventory type filter |
| `c` | show the Inventory coverage sheet, or copy the Report row |
| `y`, `Y` | copy the inspector text or the stable row ID |
| `n` | add an asset or component by hand |
| `m` | merge the selected asset into another |
| `S` | split components from the selected asset |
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
`testdata/*.golden` pin Review, the Inventory asset tree and component root,
the Inventory, Review and Report inspectors, the six-column Report at full and
narrow widths, the sort/filter/selection states and the form and inline error
states. `testdata/scans.jsonl` gives the browser its coverage denominators, and
`testdata/summary.jsonl` is the report rows the fake runner returns. The tests
cover the merged browser, tree expansion, type filters, field filters, search,
sort, grouping, coverage, Report markers, scope flags, copy actions, the
inspectors, add/merge/split confirmations, states, mouse and narrow
placements. No test needs a terminal or tmux; the capture script is an explicit
pass.

The module needs the two local replaces `../../chainkit` and
`../../chainkit/tui` because both are being rebuilt beside it.

## Captures

`scripts/capture_tmux.py` drives the interface in a private tmux server with
the hand-written [testdata/store.jsonl](testdata/store.jsonl) copied to a
temporary 0600 inventory. A second fixture with two assessments
([testdata/store-report.jsonl](testdata/store-report.jsonl)) supplies the
verified `assetlist summary` rows and their provenance. It builds both commands
in a temporary directory and shows the Review groups, inspector, field filter,
selection, bulk confirmation and note form; the Inventory asset tree, component
root, inspector and coverage sheet; the Report table and provenance inspector,
keyboard and mouse help, the palette and the missing-inventory error. Plain
text screenshots are written to [docs/captures/](docs/captures/). It fails if
either fixture changes, if an overlay cannot be left, if a session survives, or
if a process remains:

```sh
# from the inventory repository root
../../refactor/box/run tui/scripts/capture_tmux.py
```

The captures use `--theme terminal`, `NO_COLOR=1` and a fixed 110x34 pane so
they are stable text. Fifteen captures cover the Review states, the Inventory
browser and coverage sheet, the Report table and provenance inspector, help,
the palette and the error. `scripts/check.sh` runs only the script's `--help`,
so the terminal pass stays an explicit step.
