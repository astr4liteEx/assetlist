# Importing scans and scope

`assetlist import` is how a scan enters a project inventory. It reads chainkit's
shared `host`, `component`, `service` and `observation` records, report's
`scope` rows, `assetcycle-assessment` records and `assetcheck-resolution`
answers, from JSON Lines files or stdin. It never parses a scanner's XML: the scan tool (`scanparse assets` and
`scanparse results`) already does that.

```sh
{ scanparse assets scan.nessus; scanparse results scan.nessus; } \
	| assetlist import --scan scan.nessus
report scope get | assetlist import
```

One invocation adds one scanner's records for one scan. Name it with
`--scan`; without it the first input file is the name, or `-` for stdin. A
stream that names two scanners is two scans and is refused, so a mistake
cannot hide which source said what. `scanparse assets` and `scanparse results` for
one scan may arrive in separate invocations: naming the same `--scan` and
dating them the same joins the same scan record. A second scan of the same
file on the same day needs a different name. `scanparse results` observations
carry no `observed_at` of their own, so a results-only import needs `--seen`;
import the assets and results together, as above, to take the date from the
hosts.

## What the input means

| Record | Becomes |
| --- | --- |
| `host` | an asset: hostname, aliases, addresses, MACs and type |
| `service` | a port and protocol on its asset, with the name or banner |
| `component` | one OS, hardware or software component and one sighting of it |
| `observation` | one scanner claim, attached to the product's component when one is found |
| `scope` | seeds or joins an asset; the row stays on the asset as provenance |
| `assetcycle-assessment` | one checker verdict stored as `inventory-assessment` about the component named by `subject_id` |
| `assetcheck-resolution` | a person's product or hardware answer applied to the component named by `subject_id`; no scan or host is created |
| `problem` | passed through unchanged; an error stops the import |

Records from two scanners, a rescan and an older scan are all evidence.
Sightings are append-only: the importer adds observations and never rewrites
one. A rescan is a new scan and
a new sighting; importing the same scan twice appends nothing twice. A
sighting's stable identity is a fingerprint of the scan, the subject and the
shared record, so a repeat import is idempotent even after other commands
changed the file.

## The scan's identity and coverage

The scan record records the scanner, the file or name, the start and end taken
from `observed_at` when the records carry it, the date it saw things, its
coverage and its depth. Scanner, name, date, coverage and depth identify it; the start
and end times are evidence, so the assets and results of one scan join even
when their timestamps differ by a little.

- `--seen YYYY-MM-DD` sets the scan's date explicitly. It is an override: when
  the records also carry `observed_at`, `--seen` wins. Use it to join the
  asset and result stages of one scan, never to infer today's date. Import
  never uses today's date: that would fake the order of evidence.
- `--coverage complete` (the default) or `--coverage filtered` says what the
  scan covered. A filtered scan never proves absence. Pass it honestly: only a
  later complete scan of equal or greater depth marks a component `not seen`.
- `--depth N` is the scan's thoroughness, default 1.

## Matching

Assets are matched by MAC address first, then IP address, then name. A
conflicting MAC address, or the same address with a different full name, is a
different machine: an address may have been reused, so the old asset is left
alone and a second asset is created. `--site` limits matching to one site and
fills new assets, which helps when two sites use the same private addresses.

Components are matched on their asset by type and product (CPE's product key,
or the product name) and by place: an installed path, or a port and protocol.
The CPE key is chainkit/cpe's one rule, `part:vendor:product`: 2.2, 2.3 and
`x-cpe` forms are lower-cased and unescaped, the version and qualifiers are
ignored, and a wildcard, an address or a missing part/vendor/product gives no
key. Two products from one vendor stay two components.
Two installations of one product at different paths stay two components. An
asset has one OS component, and normally one hardware component, so a changed
answer on a rescan is a disagreement about that component rather than a
second record.

## Sightings and decisions

A component's current identity is projected from its observations and the
person's `overrides` every time it is read. An import:

- appends observations; it never edits or deletes one;
- never changes a verification, a rejection or an override; the one exception
  is an explicit `assetcheck-resolution` answer, which is a person's decision
  and is applied to the named component;
- reuses a rejected component for a later sighting instead of creating a new
  unverified one;
- leaves a verified component verified, even when the new value disagrees. The
  changed identity, or the disagreement between sources, puts it back on the
  `component get --todo` list until a person decides again.

An older scan imported late loses to a newer one by `seen`, then by scan and
source for a deterministic tie. Two scanners that disagree both keep their
sightings; `component get` reports the conflict and shows the newest value.

## Scope rows

A scope row that names one host or address seeds an asset, or joins the asset
that name or address already identifies. It is stored on the asset as a
`scope` entry with its report row ID, host, port and protocol, so the agreement
and the finding remain joined with provenance. Re-importing the row after report
reissued its ID updates that entry rather than adding a second one.

A range row (`10.0.1.0/24`) names many machines and cannot seed one asset. The
accepted six-kind model has no separate scope store, and `scope.csv` remains
report's home for the agreement. Import therefore reports the range row as a
warning and does not store it. Assets are not marked out of scope; that needs a
scope store and is left for a later decision.

## Assessments and resolutions

`assetcheck check` reads components and emits one `assetcycle-assessment`
for each. That kind is the stable historical identifier, not a stale project
name: assetlist's import switch accepts it, and a rename or alias needs
per-consumer evidence (this switch, stored assessments, `$id` resolvers) plus
a tested migration (U2/S22). The current contract is schema version 2: it keeps the verdict
members, names the component by `subject_id`, carries the component's asset
context (`asset`: asset and service IDs, hostname, aliases, addresses) and an
`evidence` object with the shared `observation` records it used. When a
lifecycle or vulnerability source answered, it also carries optional `support`
and `vulnx` evidence members: the support phase and end dates, and the
vulnerability source's checked time, totals, severity, known-exploited CVEs,
fixed version and top CVEs. Import stores all of that on the
`inventory-assessment`, so the asset relation, the evidence and the summary's
CVE/EoL columns survive even if the asset later changes. A verdict-only
assessment has no such members; `summary` then says the CVEs were not checked
and leaves the EoL date empty rather than inventing either.

An assessment must name `subject_id`; a shared component that never came from
this inventory cannot be attached and is refused. A version 2 assessment must
also carry `asset` and an `evidence.observations` array. An evidence
observation that names an inventory `observation_id` must still belong to the
assessment's component; a mismatched relation is refused and nothing is
written. Version 1 verdict-only assessments are still read as legacy records.

The same verdict about the same identity at the same `assessed_at` is
imported once, so running `check` twice does not add a second assessment.
The summary reads the newest assessment that still applies to the verified
identity.

`assetcheck resolve` emits `assetcheck-resolution` records for inventory
components. Import applies `product_id` and `release` as the component's
overrides and `approved_model` as its approval; it never creates an asset,
service, scan or sighting. A later `check` therefore finds the saved answers.

## Hand-off to assetcheck

`assetlist component get` prints the component view (`view_version: 1`) with
its derived `identity`, its `asset` context and its `review`, followed by one shared
`observation` record for each sighting the inventory relates to that
component. The observation's `product` is filled from the projected identity
and its `component_id` and `observation_id` extras keep the inventory
relation. That is what makes the documented pipeline carry evidence:

```sh
assetlist component get | assetcheck check --sources sources | assetlist import
assetlist component get | assetcheck resolve --sources sources | assetlist import
```

The first pipeline stores the assessment and its evidence; the second stores
the answers on the named component. `assetcheck` consumes the observation
records and does not echo them, so `import` does not create a scan for them.

## Problems and atomicity

The whole input is read before the inventory is written. An unreadable line, an
unsupported kind, a record that fails its shared schema, or an upstream
`problem` at `error` level prints a problem record and leaves the file
untouched; the command exits 1. A shared `host`, `component`, `service` or
`observation` record is version 1, and a report `scope` row is version 3; a
missing version is 1, and any other version is refused rather than decoded as
the old shape. A write that cannot complete (a changed file, a lock timeout or
a failed replacement) leaves the old file and exits 3.

## Completeness

A JSON Lines stream has no status line: a producer killed after printing good
records but before its error `problem` leaves a clean prefix. For unattended
input, pass `--expect-records N` with the number of non-blank record lines you
expect; a different count is one `records` error problem and nothing is
written. Count the producer's whole output (problems included), for example
`scanparse assets scan.nessus > scan.jsonl` then `grep -c . scan.jsonl`, or a
manifest that records the count. Without the flag, import keeps its documented
read-to-the-end behaviour and a warning-only stream still imports. The flag is
an input check, not a new record kind, and it cannot cover a producer that
stops exactly at the expected count. Upstream `problem`
records are copied through byte for byte. Warnings are passed on and the good
records are imported.

After a successful save the command prints the scan and the assets, components
and services it created or filled. Sightings are not printed; read them with
`list --kind inventory-observation` or `show`.

## Flags

| Flag | Meaning |
| --- | --- |
| `--scan NAME` | The scan's file or name; defaults to the first input file, or `-` |
| `--scanner NAME` | The scanner when the records leave it out; input may not name a different one |
| `--seen DATE` | The scan's explicit date; overrides `observed_at` when both are present |
| `--coverage complete\|filtered` | Whether the scan covered the whole scope, default `complete` |
| `--depth N` | Scan thoroughness, default 1 |
| `--site NAME` | The site new assets are at, and the only site they may match |

`--file`, `$ASSETLIST_FILE` and `./assetlist.jsonl` work as for every other
command. Files are read in order; `-` names stdin once.

## Fixtures

The tests use only hand-written records under `testdata/import/`, with
documentation addresses (`192.0.2.0/24`, `10.0.1.0/24`) and `example.test`
names. They cover a rescan, an older scan imported late, two scanners that
disagree, a reused address, a filtered scan, a rejection seen again, scope
provenance and upstream errors. No real scan is read or stored.
