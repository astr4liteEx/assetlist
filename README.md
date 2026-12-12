<div align="center">

# assetlist

**Keep one project's assets, the things that run on them, and the evidence about them in one local file.**

[![CI](https://github.com/astr4liteEx/assetlist/actions/workflows/ci.yml/badge.svg)](https://github.com/astr4liteEx/assetlist/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)
![Linux amd64/arm64](https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-lightgrey)
[![License: MIT](https://img.shields.io/badge/license-MIT-yellow.svg)](LICENSE)

[Overview](#overview) • [Install](#install) • [Quick start](#quick-start) • [Commands](#commands) • [Records](#records) • [Extensions](#extensions) • [Settings](#settings) • [Exit codes](#exit-codes) • [Recipes](#recipes) • [Development](#development) • [License](#license)

</div>

## Overview

`assetlist` keeps one project's assets, components, services, scans and observations in one local JSON Lines file. It is the file's only writer, and it is built on chainkit's shared kinds and packages. The `assetlist` and `assetlist-tui` commands are its two binaries and share one version and one local release archive.

The inventory is client data: it never leaves the project unless a person exports it. Keep the file local to the project, out of version control, and delete it with the project. Only hand-written fixtures with documentation addresses live in this repository. No scans, real inventories, client data, credentials or build output belong here.

- **One file.** `assetlist` creates a private `assetlist.jsonl` (mode 0600), replaces it atomically and takes the folder lock for each write, so a reader sees the old file or the new one.
- **Sightings and decisions stay apart.** A scan import appends observations; a person verifies or rejects the component's exact identity with a note. A later sighting never silently confirms or reopens a decided record.
- **Review is derived.** `component get --todo` prints only the components that need a person; the to-do state comes from the current observations and the stored decision, never a stored flag.
- **Summary rows for the report.** `summary` prints one `inventory-summary` record per product, version and finding, with the six report columns and the provenance behind them.
- **A terminal view.** `assetlist-tui` is an extension with Review, Inventory and Report spaces; it reads and changes data only through the public commands.

It is not a scanner, a vulnerability checker or a report renderer. Scans come from [scanparse](https://github.com/astr4liteEx/scanparse), verdicts from [assetcheck](https://github.com/astr4liteEx/assetcheck), and rows become a report table in [report](https://github.com/astr4liteEx/report).

## Install

This release is `v0.1.0`. One archive carries both binaries. **From a release archive:** download `assetlist_0.1.0_linux_amd64.tar.gz` (or `assetlist_0.1.0_linux_arm64.tar.gz`) and `SHA256SUMS`, check the checksum, extract the archive and run its installer:

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar xzf assetlist_0.1.0_linux_amd64.tar.gz
sh assetlist_0.1.0_linux_amd64/install.sh --bin-dir "$HOME/.local/bin"
```

`install.sh` copies `bin/assetlist` and `bin/assetlist-tui`; `--prefix DIR` installs into `DIR/bin`. The archive also carries `README.md`, `LICENSE` and `schema/`.

**From a checkout** (Go 1.27 or newer): `scripts/install.sh` builds both binaries into `~/.local/bin`, `$PREFIX/bin`, or a folder you pass:

```sh
scripts/install.sh --bin-dir "$HOME/.local/bin"
```

The TUI is a nested Go module. Build it directly with `(cd tui && go build -o ../bin/assetlist-tui ./cmd/assetlist-tui)`. `scripts/release.sh --snapshot` builds the local Linux archives with `SHA256SUMS`.

Part of the [suite](https://github.com/astr4liteEx/suite); once the first release is published, install it with `suite install assetlist`.

> [!IMPORTANT]
> assetlist is developed and tested on Linux, and releases are Linux only.

## Quick start

`assetlist init` makes an empty inventory in the current folder. Add an asset, add a component, verify it, then print the report rows:

```sh
assetlist init
assetlist asset add --hostname web01.example.test --ip 192.0.2.10 --type server
assetlist component add --type software --asset A-001 \
  --product "Apache Tomcat" --version 8.5.62 --cpe cpe:/a:apache:tomcat
assetlist component verify C-001 --note "version page on 8080"
assetlist summary | jq -c 'select(.kind == "inventory-summary")'
```

A hand-added component is verified by default; `--unverified` leaves it for review. A scan import does the opposite: it starts every component unverified, so a person sees what the scanner claimed before it reaches a report.

The default file is `./assetlist.jsonl`. Name another with `--file PATH` or `$ASSETLIST_FILE`. The file is created private and replaced atomically; a write that cannot complete writes nothing and exits 3.

## Commands

| Command | Reads | Emits or does |
| --- | --- | --- |
| `assetlist init` | | makes an empty inventory in this folder |
| `assetlist import [<file>...]` | shared `host`, `component`, `service`, `observation` and report `scope` records | appends sightings for one scan; never changes a verification or rejection |
| `assetlist asset add` | flags | one `inventory-asset` |
| `assetlist asset get [<id>...]` | the inventory | `inventory-asset` records |
| `assetlist asset set <id> <member> <value>` | the inventory | the changed `inventory-asset` |
| `assetlist asset merge <source> --into <target>` | the inventory | merges one asset into another and keeps the target |
| `assetlist asset split <asset> <component>...` | the inventory | moves named components to a new asset |
| `assetlist component add` | flags or `--from additions.jsonl` | one `inventory-component` |
| `assetlist component get [<id>...]` | the inventory | component views with computed identity, review flags and related observations; `--todo` selects only the work queue |
| `assetlist component set <id> <member> <value>` | the inventory | corrects one identity member or a note |
| `assetlist component unset <id> <member>` | the inventory | clears one correction or note |
| `assetlist component verify <id>...` | the inventory | records verification with a required note and the exact identity |
| `assetlist component reject <id>...` | the inventory | records a rejection with a required note, so a later scan cannot present it as new |
| `assetlist summary` | the inventory | one `inventory-summary` per product, version and finding |
| `assetlist list` | the inventory | every stored record; `--kind` filters |
| `assetlist show <id>` | the inventory | one record with what is derived about it |
| `assetlist tui` | the inventory | runs the `assetlist-tui` extension |

A command that changes one named record takes `--if-rev <rev>`; pass the record's printed `rev` to refuse the change if the record changed since it was read. A stale revision is exit 3 and nothing is written. `asset merge` and `asset split` take repeatable `--if-rev ID=REV` guards for every record their preview named.

`assetlist import` joins one invocation to one scan. `--scan` names it, `--seen` sets the scan's explicit date, `--coverage filtered` stops a partial scan proving absence, and `--depth` says how thorough it was. `--expect-records N` refuses an unattended stream unless it has exactly N non-blank records, so a producer killed after a clean prefix is caught. Imports append sightings and never change a verification, rejection or override.

## Records

Every record has `kind` and `schema_version`. The inventory holds `inventory-asset`, `inventory-component`, `inventory-service`, `inventory-observation`, `inventory-assessment` and `inventory-scan`, plus `inventory-summary` and `inventory-component-view` output records. Shared `host`, `component`, `service`, `observation` and report `scope` records are imported, not stored as foreign kinds.

An `assetlist component get` view looks like this (trimmed):

```json
{"kind":"inventory-component","schema_version":1,"view_version":1,
 "id":"C-001","type":"software","asset_id":"A-001",
 "identity":{"asset_id":"A-001","product":"Apache Tomcat","version":"8.5.62","cpe":"cpe:/a:apache:tomcat"},
 "verification":{"state":"verified","at":"2026-01-02T09:00:00Z","note":"checked the version page",
                 "identity":{"asset_id":"A-001","product":"Apache Tomcat","version":"8.5.62","cpe":"cpe:/a:apache:tomcat"}},
 "review":{"flags":[]}}
```

- `identity` is computed from the current sightings and the person's overrides every time it is read; the stored component does not copy the scanner's value.
- `verification` names the state (`verified`, `unverified` or `rejected`), the date, the note and the exact identity that was decided. Verification does not follow a later sighting: if the computed identity changes, the component returns to the to-do list while its state and note stay recorded.
- `review.flags` carries typed `unverified`, `changed`, `seen_again`, `stale` and `not_seen` flags. The view is versioned by `view_version`.
- Related sightings follow the component as shared `observation` records with `component_id` and `observation_id` extras, so `assetcheck` and `assetlist import` keep the relation without guessing by product name.

The component view is bounded to 16 MiB. [docs/import.md](docs/import.md) gives the matching rules for scans, rescan and older-scan cases, disagreeing scanners, reused addresses and filtered coverage.

## Extensions

`assetlist <verb>` runs a built-in if there is one, otherwise the first `assetlist-<verb>` on `PATH`. `assetlist tui` is that path to the separate `assetlist-tui` binary. It has Review, Inventory and Report spaces; it reads through the public commands and changes the file only by running them. It needs a terminal.

```sh
PATH="$HOME/.local/bin:$PATH" assetlist tui
PATH="$HOME/.local/bin:$PATH" assetlist --file project.assetlist.jsonl tui
```

An explicit `--file` after `tui` wins over the host value, which wins over `$ASSETLIST_FILE`, then `./assetlist.jsonl`. The TUI is trusted code that runs with your permissions, and no sandbox is claimed. Install and run only code you trust. Keys and captures are in [tui/README.md](tui/README.md).

## Settings

assetlist reads no settings file. The file is named by `--file`, then `$ASSETLIST_FILE`, then `./assetlist.jsonl`:

```sh
export ASSETLIST_FILE="$PWD/project.assetlist.jsonl"
assetlist component get --todo
assetlist summary
```

The file is created 0600 and replaced atomically. A write takes the folder lock; each command writes a replacement, re-reads and hashes the target, and renames only if it still has the revision it read. An editor that writes the file in place without taking the lock is outside this guarantee: a change made between the final re-read and the rename can still be overwritten. Use the commands, or stop the editor before a write.

## Exit codes

- `0`: success
- `1`: input problems, an error-level upstream problem, or the inventory could not be read
- `2`: usage error
- `3`: a stale revision, a lock timeout or a failed write; nothing is written

## Recipes

Import one scan's assets and evidence:

```sh
{ scanparse assets scan.nessus; scanparse results scan.nessus; } \
  | assetlist import --scan scan.nessus --seen 2026-12-01
```

Ask a question of the evidence, then save the answer on the component:

```sh
assetlist component get | assetcheck check --sources sources --vulnx vulnx | assetlist import
assetlist component get | assetcheck resolve --sources sources | assetlist import
```

Review only what needs a person:

```sh
assetlist component get --todo
assetlist component verify C-001 --note "package list checked on the host"
assetlist component reject C-009 --note "removed, stale registry entry"
```

Turn the verified inventory into the report table's rows:

```sh
assetlist summary | knowledgebase match --type report-finding --emit table
```

Correct a split made by mistake, or join an asset made by mistake:

```sh
assetlist asset merge A-002 --into A-001
assetlist asset split A-001 C-002 C-003 --hostname web02.example.test --ip 192.0.2.11
```

## Development

```sh
scripts/check.sh
```

The check covers the public boundary, documentation links, shell syntax, `gofmt`, `go build`, `go vet` and the Go tests for the command and for [the TUI module](tui/README.md). The stored model is recorded in the [stored-model ADR](docs/adr/0001-stored-model.md); [docs/summary.md](docs/summary.md) describes the summary rows.

## License

MIT. See [LICENSE](LICENSE).
