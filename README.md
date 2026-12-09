# inventory

Keep one project's assets, the things that run on them, and the evidence about
them in a single local JSON Lines file. The inventory is client data: it never
leaves the project unless a person exports it.

This repository is the phase 6 rebuild. It starts from the `inventory` parts of
the `cross-tool-plugins` snapshot and is being moved onto
chainkit shared kinds and packages. The proof stays in
`cross-tool-plugins` until this repository is ready.

The stored model is decided in
[docs/adr/0001-stored-model.md](docs/adr/0001-stored-model.md): one component
kind, source sightings kept apart from the person's decisions, and
verification on the component. Code, commands and tests follow in steps
6.2-6.5 and wait for phase 4's shared kinds; this repository currently holds
only the decision and its starting layout.

No scans, inventories, client data, credentials or build output belong in this
repository. Fixtures are hand-written and use documentation addresses.

Run `scripts/check.sh` before finishing. While there is no code it checks the
public boundary and the documentation, and says so instead of running code
tests.

## Status

- Step 6.1: repository created from the isolated skeleton, stored-model ADR
  accepted, and `scripts/check.sh` added. No code yet.
- Branch `rebuild` is the integration branch. The repository has no remote.
