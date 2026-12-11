# From the inventory to the report table

`assetlist summary` turns a project inventory into the rows of the report
table. It reads the whole inventory, changes nothing and works offline: it
does not call `knowledgebase`, `vulnx`, `assetcheck` or any other command. It prints one
`inventory-summary` record per table row, followed by any `problem` records.

```sh
assetlist summary | knowledgebase match --type report-finding --emit table
```

The TUI's Report view reads this command too, with the verified-only default,
and shows each row's six columns read-only. Its action menu can explicitly
turn on the same `--include-unverified`, `--allow-incomplete` and
`--include-not-seen` previews; the header names the active scope, and turning
every option off returns to the default. The table never changes a record.

## The six columns

Each record keeps the table's columns:

| Column | Record member | Where it comes from |
| --- | --- | --- |
| Software | `product` | the verified identity, or the manufacturer and model for hardware |
| Version | `version` | the verified version, or the model for hardware |
| CVEs | `cves` | the assessment's `vulnx` evidence: totals, worst severity, known exploited and the top CVEs |
| Unsupported | `unsupported` | the assessment's answer: `yes`, `no`, `unless-extended` or `unknown` |
| EoL Date | `support.ends` and `eol_date` | the assessment's support phase; the extended end is used when that is all the assessment has |
| Affected assets | `targets` | every verified component in the row, with its asset ID, hostname and addresses |

`eol_date` is the compact form of `support.ends` (or `support.extended_ends`);
both are present so a template can use either. `support`, `latest`,
`outdated`, `action`, `stale` and `reasons` keep the checker's verdict. When a
component has more than one assessment, the newest `assessed_at` that still
applies to the identity is the one used, then the higher ID for a tie; the
component view uses the same rule.

These typed members are the contract report's six-column layout reads; report
owns the Markdown layout and the section, not the rows. The primary members are
`product`, `version`, `cves`, `unsupported`, `support`/`eol_date` and
`targets`; report keeps the documented fallbacks for older rows. See report's
`report/docs/table-layout.md` guide and the contract test in
`internal/app/report_output_test.go`. This command writes the rows; it does
not render a table or call report.

`support` and `vulnx` come from the imported assessment, whose producer is
assetcheck with lifecycle facts from the source platform. When an older
verdict-only assessment has no `vulnx` member, `cves.error` is `not checked`;
when it has no `support` member, `eol_date` is empty. The command does not
invent either column.

A row names its finding, and a component appears in only one:

| `finding` | Contains |
| --- | --- |
| `network-device` | hardware, firmware and software on assets of type `network-device` or `printer` |
| `operating-system` | an `os` component on any other asset |
| `hardware` | a `hardware` component on any other asset |
| `software` | a `software` component on any other asset |

The network-device check comes first, so a firmware component on a router does
not also appear as an operating system.

Rows with the same finding, report identity and assessment facts are one row,
even when their components are on different assets. `targets` lists every
affected asset. This is why one product and version appears once for many
machines.

## Verified only by default

`summary` reports a component only when a person verified it:

- `verified` components are reported when the assessment still applies to the
  identity the person confirmed. If the identity changed, or the assessment is
  missing or out of date, the component is refused with an error and the
  command exits 1; the other rows are still printed.
- `unverified` components are left out, and one warning says how many were
  left out. `--include-unverified` prints them, marked `verified: false` and
  `verification.state: unverified`, for review before a report.
- `rejected` components are never printed.
- A component a later complete scan of equal or greater depth did not see is
  left out, with a warning. `--include-not-seen` prints it with
  `not_seen: true`; a filtered scan never proves absence.

The explicit options are for previews and exceptions:

| Flag | Meaning |
| --- | --- |
| `--include-unverified` | Also print unverified components |
| `--allow-incomplete` | Print verified rows whose assessment is missing or out of date, marked `assessment_status: stale` or `missing` |
| `--include-not-seen` | Print components a later complete scan did not see |

`--allow-incomplete` does not invent facts. A stale row uses the old
assessment's values and is marked `stale: true`; a row with no assessment has
`cves.error: "not assessed"`, `unsupported: "unknown"` and no support date. A
warning says how many rows are incomplete.

## Identity and order

The row's `id` is stable: `SUM-` and the first eight bytes of a SHA-256 hash of
the finding, the report identity (product, version, edition, build, CPE,
manufacturer, model, product ID, release and backported flag) and the
assessment facts. It deliberately excludes the affected assets, the
verification date and the assessment date, so importing another scan or
adding another asset to a row does not change the row's ID or the text a
report can replace later.

Rows are ordered by finding (`network-device`, `operating-system`, `hardware`,
`software`), then product, version and ID. Targets inside a row are ordered by
hostname, asset ID and component ID. The inventory file's line order does not
affect the output.

## Provenance

Every row keeps what a reader needs to check it:

- `verification.state` is `verified` or `unverified`.
  `verification.decisions` lists each component's decision date and note.
- `provenance.components` names the component IDs in the row.
- `provenance.assessments` names the assessment used for each component, its
  date and whether it is `current` or `stale`.
- `provenance.sources` lists the distinct source types, scan IDs and sighting
  dates behind those components.
- `conflicts` carries any member two sources disagree about, without
  discarding either sighting.
- `not_seen` and `changed` are present when they apply.

Unknown members on these objects are kept by a reader following the shared
record rules, and the schema allows them.

## Report output

Every row is one JSON object on one line, in the order below the columns. The
six values stay typed: `cves` is an object with a totals count and CVE objects,
`support` is an object with the phase and its end dates, and `targets` is an
array of objects with the asset ID, hostname and addresses. A renderer or
redactor can therefore mask a target or a CVE by its member rather than parse
a display string. Reading the same inventory twice produces the same lines;
the tests in `internal/app/report_output_test.go` check both the hand-written
fixture and the recorded assetcheck v2 assessment path.

## Problems and exit status

The command reads the whole inventory before printing. A malformed or
unreadable inventory prints `problem` records and exits 1 without rows. The
command's own refusal of a verified row is an error-level `problem`, so a
partial report cannot be mistaken for a complete one. Warnings (unverified
components left out, missing coverage, allowed incomplete rows) do not change
the exit status. `problem` records are valid shared records, like every other
problem the tool prints.

The schema is [schema/inventory-summary.schema.json](../schema/inventory-summary.schema.json).
Only hand-written fixtures under `testdata/` are used; no real inventory or
scan is stored in this repository.
