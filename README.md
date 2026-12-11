# assetlist

Keep one project's assets, the things that run on them, and the evidence about
them in a single local JSON Lines file. The inventory is client data: it never
leaves the project unless a person exports it.

This repository is built on chainkit's shared kinds and packages. The
assetlist and assetlist-tui commands are its two binaries and share one
version and one local release archive. It is checkout-only for now: build from
this checkout or the sibling workspace; no published module or `go install`
path exists. `scripts/release.sh --snapshot` builds the local Linux archives
and `scripts/install.sh` installs from the checkout.

The stored model is decided in
[docs/adr/0001-stored-model.md](docs/adr/0001-stored-model.md): one component
kind, source sightings kept apart from the person's decisions, and
verification on the component. The `assetlist.jsonl` store, the basic commands,
import, verification, merge and split are implemented.

Keep the file local to the project, out of version control, and delete it with
the project. Only hand-written fixtures with documentation addresses live in
this repository. No scans, real inventories, client data, credentials or build
output belong here.

## Basic commands

`--file <path>`, `$ASSETLIST_FILE`, or `./assetlist.jsonl` names the store.
The file is created private (0600) and replaced atomically, so a reader sees
the old file or the new one. Commands that write take the folder lock, so two
`assetlist` commands are serialized; each writes a replacement, re-reads and
hashes the target, and renames only if it still has the revision it read. A
command that could not complete that write writes nothing and exits 3. An
editor that writes the file in place without taking the lock is outside this
guarantee: a change made between the final re-read and the rename can still be
overwritten. Use the commands, or stop the editor before a write.

```sh
assetlist init
report scope get | assetlist import
{ scanparse assets scan.nessus; scanparse results scan.nessus; } \
	| assetlist import --scan scan.nessus
assetlist asset add --hostname web01.example.test --ip 192.0.2.10 --type server
assetlist asset get
assetlist asset set A-001 site headquarters
assetlist asset merge A-002 --into A-001
assetlist asset split A-001 C-002 C-003 --hostname web02.example.test --ip 192.0.2.11
assetlist component add --type software --asset A-001 \
	--product "Apache Tomcat" --version 8.5.62 --cpe cpe:/a:apache:tomcat
assetlist component get C-001
assetlist component get --todo
assetlist component get | assetcheck check --sources sources | assetlist import
assetlist component get | assetcheck resolve --sources sources | assetlist import
assetlist component verify C-001 --note "version page on 8080"
assetlist component verify C-001 --version 8.5.63 --note "vendor advisory"
assetlist component reject C-009 --note "removed, stale registry entry"
assetlist component set C-001 version 8.5.63
assetlist component unset C-001 version
assetlist component set C-001 notes "rack 2, checked with the owner"
assetlist summary
assetlist list --kind inventory-observation
assetlist show C-001
```

A hand-added component is verified by default; `--unverified` leaves it for
review. `component verify` and `component reject` record the date, a required
note describing how the record was checked, and the exact identity that was
decided. Verification does not follow a later sighting: if the computed
identity changes, the component returns to the to-do list while its state and
note stay recorded. A rejection is retained, so a later scan cannot present a
known false positive as new. `component get --todo` prints only the components
that need a person; the to-do state is always derived from the current
observations and the stored decision, never stored itself.

A command that changes one named record also takes `--if-rev <rev>`: pass the
record's printed `rev` to refuse the change if the record changed since it was
read. A stale revision is exit 3 and nothing is written; re-read and try again.
`assetlist-tui` uses this for verification, rejection, note edits, version
corrections, merge and split. `asset merge` and `asset split` take the
repeatable `--if-rev ID=REV` form so one command can guard every record its
preview named; merge guards the source, target and moved components, while
split guards the source and moved components (the new asset has no revision
yet). A missing or changed guarded record is exit 3 and the whole change is
refused.

`assetlist import` merges shared `host`, `component`, `service` and
`observation` records and report `scope` rows. One invocation is one scan:
`--scan` names it, `--seen` sets the scan's explicit date (the same name and
date join `scanparse assets` and `scanparse results` for one scan; it overrides
the records' `observed_at` when given), `--coverage filtered` stops a partial
scan proving absence, and
`--depth` says how thorough it was. Imports append sightings and never change a
verification, rejection or override; re-importing the same scan adds nothing
twice. Scope rows name one host or address and stay on the asset as provenance;
range rows are warned about, because the six stored kinds have no scope store.
Upstream error problems leave the file untouched and exit 1. A shared record
whose `schema_version` this importer does not know is refused the same way;
missing versions are 1, and a report `scope` row is version 3. For unattended
input, `--expect-records N` refuses the import unless the stream has exactly N
non-blank records, so a producer killed after a clean prefix is caught. A write
that cannot complete exits 3. See [docs/import.md](docs/import.md) for the matching
rules and every case.

`asset merge <source> --into <target>` corrects an asset split by mistake. The
target's hand-written values win, its empty members are filled from the source,
and the source hostname and aliases remain aliases. Services at the same port
and protocol become one service; every other service, component, observation
and decision moves to the target. The source asset disappears.

`asset split <asset> <component>...` corrects an asset joined by mistake. It
creates an asset from the same flags as `asset add` and moves the named
components, their observations and their services to it. A service is copied
when a component or sighting stays behind, and moves when nothing does.
Verification, rejection and assessments are stored history and are never
rewritten: a verified component whose place changed returns to the to-do list,
while a rejection is only to-do again after a sighting dated after the
rejection. Observations keep the scan date, so a same-day rescan is not
distinguished as later.

Several components can be added by hand in one file, one JSON object per line:

```json
{"type":"software","asset_id":"A-001","identity":{"product":"nginx","version":"1.24.0"}}
{"type":"software","asset_id":"A-001","path":"/opt/tomcat","identity":{"product":"Apache Tomcat","version":"8.5.62"}}
```

`assetlist component add --from additions.jsonl` asks `Add N items as
verified?` on a terminal; answering no adds them unverified. `--verified` and
`--unverified` skip the question, and one of them is required without a
terminal. Scan imports are never asked about and always start unverified.

A component's current identity is computed from its source sightings and the
person's overrides every time it is read, so the stored component does not
copy the scanner's value. `component get` and `show` also print the derived
to-do state and any disagreement between sources. `component get` prints the
component's asset context (with `view_version: 1`) and then its related
sightings as shared observation records, so the pipeline to `assetcheck`
carries the relation and the evidence to `assetlist import` without guessing
by product name. The view's `review` carries typed `unverified`, `changed`,
`seen_again`, `stale` and `not_seen` flags; the `reasons` words are for people,
not for a consumer to parse. `component set <id> notes
<text>` edits the free-text note without touching the identity, overrides or
verification; `component unset <id> notes` clears it. The TUI's note form
uses this command.

`assetlist summary` prints the report table's rows from the verified
assetlist. It works offline and prints one `inventory-summary` record per
product, version and finding, with the six table columns (product, version,
CVEs, unsupported, end-of-life date and affected assets) and the provenance
to check them. Unverified components are left out with a warning by default;
`--include-unverified` previews them. A verified row whose assessment is
missing or out of date is refused unless `--allow-incomplete` is given, and a
component a later complete scan did not see is left out unless
`--include-not-seen` is given. See [docs/summary.md](docs/summary.md) for the
row shape, the finding classes and the exact flags.

Run `scripts/check.sh` before finishing. It checks the public boundary,
documentation links, shell syntax, and `gofmt`, `go build`, `go vet` and the Go
tests for the command and for [the TUI module](tui/README.md).

## The terminal interface

`assetlist tui` is a separate `assetlist-tui` binary found on `PATH` through
extension dispatch. It has Review, Inventory and Report spaces, reads through
the public commands and changes the file only by running them. It needs a
terminal; build it and read [tui/README.md](tui/README.md) for its keys.
The TUI is an extension: it is trusted code that runs with your permissions,
and no sandbox is claimed. Install and run only code you trust.

```sh
(cd tui && go build -o ../../bin/assetlist-tui ./cmd/assetlist-tui)
PATH="$PWD/../bin:$PATH" assetlist tui
PATH="$PWD/../bin:$PATH" assetlist --file project.assetlist.jsonl tui
```

`assetlist --file PATH tui` carries the host's file into the TUI, and
`assetlist tui --file PATH` names it directly. An explicit `--file` after
`tui` wins over the host value, which wins over `$ASSETLIST_FILE`, then
`./assetlist.jsonl`.

Review is the daily work queue; Inventory is one browser whose asset rows
expand to their components and services, with type filters, search, sort,
grouping, an on-demand inspector and a coverage sheet. Report is a full-width
read-only table of the six `assetlist summary` columns — Software, Version,
CVEs, Unsupported, EoL Date and Affected assets — with sort, search, grouping,
field filters, state markers and an on-demand provenance inspector. It keeps
the command's verified-only default and refreshes with `ctrl-r`; the action
menu can explicitly include unverified, incomplete or not-seen rows for a
preview. Plain text captures of the three spaces and the main key states, made
by [tui/scripts/capture_tmux.py](tui/scripts/capture_tmux.py), are in
[tui/docs/captures/](tui/docs/captures/).

## Implemented

- Repository created from the isolated skeleton and the stored-model
  ADR accepted.
- Six record kinds and their validation, the atomic JSON Lines
  store, the model projection and review rules, basic asset and component
  commands, hand-written ADR fixtures and Go tests.
- `component verify`, `component reject`, `component get --todo`,
  the bulk hand-addition prompt and its fixtures and tests.
- `asset merge` and `asset split`, moving observations and
  decisions atomically without rewriting the history they record.
- `assetlist import`, merging shared records and report scope rows into
  assets, components, services, scans and append-only observations, with the
  rescan, older-scan, disagreeing-scanner, reused-address and filtered-scan
  cases covered by hand-written fixtures.
- `assetlist/tui`, a separate Go module with Review, Inventory and
  Report spaces. It reads and changes data only through the commands;
  verification and rejection name the record revision they read. Review is a
  grouped work queue; Inventory is one browser with expandable asset rows,
  filters, sort/group, an on-demand inspector and a coverage sheet. Report is
  a read-only six-column summary table with sort, search, filters, grouping,
  state markers, an on-demand provenance inspector and explicit preview
  scope; a refused or malformed summary stays visible without stopping the
  other spaces.
- `assetlist summary`, the stable `inventory-summary` rows with the
  six report columns, provenance and the verified-only default. The schema is
  published in `schema/`; the fixtures cover verified rows, unverified
  previews, conflicts, coverage, stale assessments and stable identities.
- `component get` carries the asset context and related shared
  observations; import stores the assessment's asset context and evidence and
  applies `assetcheck-resolution` answers to the named component.
- The exact write/exit contract (exit 3 for stale or failed writes,
  16 MiB record limit), typed review flags in the versioned component view,
  merge/split revision guards and report-output contract tests.
- The TUI carries the host's `--file` into the extension, names the
  guarded source, target and component revisions in its merge/split
  confirmation, and documents the live flag, theme path and help.
- Branch `rebuild` is the integration branch. The repository has no remote.
