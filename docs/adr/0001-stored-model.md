# ADR 0001: one component kind, sightings apart from decisions

Status: accepted, 2026-12-09.

This is the stored model for `assetlist`, decided before any of phase 6's code
is written. The command behaviour that follows from it is in steps 6.2-6.5.
The shared `component` and `observation` kinds come from phase 4; this ADR
describes how the inventory stores and reads them, not a Go API.

## Context

The proof has separate `inventory-os`, `inventory-hardware` and
`inventory-software` kinds. They share their identity, assessment and
lifecycle, so commands, schemas and views are repeated three times. Its
records hold the current value, with the last scanner value kept only in an
`observed` map, and scanner claims are separate records. Import order can
therefore change a value, an older scan imported late can overwrite a newer
one, and nothing records whether a person checked the result.

The accepted design keeps one project inventory, one writer, stable IDs, a
single JSON Lines file, atomic writes, revisions and the rule that hand edits
win. It replaces the three component kinds with one, replaces claims with
observations, and separates what a source saw from what a person decided.

## Decision

### File and kinds

The inventory is one `assetlist.jsonl` file. It stays local client data and
is never committed with fixtures. Every line is one record; unknown lines and
unknown members are preserved. Commands that write take the folder lock and
replace the file atomically, so readers see the old file or the new one. Each
write re-reads and hashes the target immediately before the rename; a command
that sees a different revision writes nothing and exits 3. An editor that
writes the file in place without the lock is outside that guarantee, because it
can change the file between the final re-read and the rename. A record is
limited to the shared reader's 16 MiB line, so the tool never writes a line it
could not load again.

Six kinds are stored:

| kind | what it holds |
| --- | --- |
| `inventory-asset` | a machine or device: hostname, aliases, addresses, MACs, site, type |
| `inventory-component` | one assessable thing of type `os`, `hardware` or `software`, its place, overrides and verification |
| `inventory-service` | a port and protocol on an asset, and what answers there |
| `inventory-observation` | one source's sighting of an asset, component or service |
| `inventory-assessment` | evidence and a verdict about one exact component identity |
| `inventory-scan` | the scan that produced observations, including its coverage |

`inventory-snapshot` remains a printed marker, not a stored kind. There is no
separate decision kind: a decision is a person's member of a component.

`inventory-component.type` has the values `os`, `hardware` and `software`.
Network devices are not a fourth type; the report classifies them from their
hardware and software components. A component is attached to an asset and may
also be attached to a service. Its place is the asset plus the path or service
where it was found, so two installations of the same product are two
components.

A component's identity members are manufacturer, model, product, version,
edition, build, CPE, product ID, release, back-ported flag and place. The
component record itself stores only the stable relationship and the
person's decisions. Computed identity values are not copied into it.

### Sightings

An observation is append-only. It carries:

- its own ID, `schema_version` and `kind`;
- `source`, with the scanner or `manual` as its type, and the scan's ID when
  there is one;
- `seen`, the date the source saw it. For a scan this is the scan's date, not
  the import date;
- the asset, component and service it is about, when known;
- the identity members the source claims;
- the claim detail: unsupported, missing update or vulnerable, plus plugin
  IDs, CVEs, severity, fixed version and the source's other fields.

An import only adds observations and scans (and components or assets it has
to create). It never changes an existing observation, a verification or an
override. One observation is one scanner result about one product, not a
whole host. The optional `product` member from the shared kind is what lets a
claim name the component it belongs to.

### Decisions and the current value

A person's decisions live on the component:

- `overrides`: the identity members a person set or corrected, and nothing
  else. Clearing one removes it from the map, so the source value applies
  again.
- `verification`: `state`, `at`, `note` and the exact `identity` that was
  decided. The identity snapshot is what keeps a later scan from silently
  extending an old verification to a value nobody checked.
- `approved_model`: approval to send a hardware model to a knowledge source.
  Changing the model withdraws it.

The current value is computed on every read:

1. an override wins for that member;
2. otherwise the newest observation carrying that member wins, ordered by
   `seen` and then by source/scan ID for a deterministic tie;
3. import order never matters.

An older scan imported late therefore loses to a newer one. Two scanners that
disagree keep both observations and are both visible; the current value is
still deterministic and the disagreement is reported as a review reason. No
sighting is deleted to resolve a conflict. Removing an override simply
recomputes the value, which is how an edit is undone.

The assessment is not part of this projection. It is separate evidence about
the identity it names and applies only while the computed identity still
matches. An assessment may also keep the asset context and the shared
observation records it used, so the evidence-in-assessment hand-off does not
lose the relation to the component, asset or service.

### Verification

`verification.state` is one of:

| state | meaning | default |
| --- | --- | --- |
| `unverified` | not checked by a person | anything created by a scan or import |
| `verified` | a person confirmed this exact identity | anything added by hand |
| `rejected` | a person decided this record is not real or not wanted | never automatic |

Every verification or rejection records its date and a note saying how it was
checked. `verify --version` corrects the version (an override) and verifies in
the same change. Rejection never deletes the component, so a later scan
cannot present the same thing as new.

An import never changes a verification or override. After a later scan:

- a verified component whose computed identity differs from the verified
  identity goes back on the to-do list;
- a rejected component that is seen again goes back on the to-do list; a
  sighting counts only when its date is after the rejection's date, because
  observations keep the scan date and a same-day rescan is not distinguished;
- the state and its note stay as recorded until a person decides again;
- agreeing sightings do not disturb the verification.

The to-do list is derived: a component is on it when it is `unverified`, or
when it is `verified` or `rejected` and a later sighting needs review. To-do
is not another stored state.

Hand additions are verified by default. A bulk hand addition asks first
(`Add 42 items as verified?`); answering no adds them unverified, Ctrl-C adds
nothing, and `--verified` or `--unverified` skips the question. Without a
terminal one of those flags is required. Scan records are never asked about.

### Absence and coverage

Nothing is deleted because a scan did not see it. A scan records whether it
was complete or filtered and its depth. A component becomes `not seen` only
when a later complete scan of equal or greater depth misses it. A filtered
scan never counts as complete, and absence never changes a verification.

### What the file does not store

- No computed identity, status or to-do marker: they are read from
  observations, overrides and verification.
- No second copy of a scanner result.
- No real client data in this repository or its fixtures.

## How the model is checked

Step 6.2 adds hand-written fixtures and tests for these cases before commands
build on them:

- an older scan imported late leaves a newer value current;
- two scanners disagree, both sightings survive and the conflict is visible;
- an override is applied, removed and reapplied without losing the source
  values;
- a verified or rejected component is unchanged by import, but appears on the
  to-do list when the new sighting disagrees;
- a rejected component is not recreated as a new unverified one;
- a filtered scan does not mark anything `not seen`, while a complete scan of
  equal depth does;
- an assessment whose identity no longer matches does not apply.

## Alternatives considered

- **Keep OS, hardware and software as three kinds.** Rejected: the same
  fields, commands and checks would remain repeated, and a scan that changes
  its classification would have to move records between kinds.
- **Keep the current value in the record with an `observed` map.** Rejected:
  it cannot represent more than the last source, makes import order matter
  and loses the evidence needed to undo an edit or explain a disagreement.
- **Store decisions as their own record kind.** Rejected: every read would
  join a record to its decision, and the accepted design leaves one component
  as the subject. The component's decision members are enough, with the
  frozen verified identity for audit.
- **Keep only the latest sighting per member.** Rejected: it would discard
  disagreement and history, and make the older-scan-imported-late case
  depend on arrival order.

## Consequences

- Step 6.2 implements this model and its fixtures. Step 6.3 imports shared
  records and report scope records as observations and assets. Step 6.4 adds
  verification commands and the to-do view. Step 6.5 adds asset merge and
  split on the asset evidence.
- The repository needs phase 4's shared kinds before the model can be coded
  against chainkit; until then only this ADR and the repository skeleton
  exist.
- Existing proof records migrate by kind: each OS, hardware and software
  record becomes one component plus one hand or scan observation, keeping its
  source and date. No real inventory is needed for the migration.
