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
verification on the component. Step 6.2 implements that model, the
`inventory.jsonl` store and the basic commands; import, verification commands
and merging follow in steps 6.3-6.5.

Keep the file local to the project, out of version control, and delete it with
the project. Only hand-written fixtures with documentation addresses live in
this repository. No scans, real inventories, client data, credentials or build
output belong here.

## Basic commands

`--file <path>`, `$INVENTORY_FILE`, or `./inventory.jsonl` names the store.
The file is created private (0600), written atomically, and never overwritten
after another command changed it.

```sh
inventory init
inventory asset add --hostname web01.example.test --ip 192.0.2.10 --type server
inventory asset get
inventory asset set A-001 site headquarters
inventory component add --type software --asset A-001 \
	--product "Apache Tomcat" --version 8.5.62 --cpe cpe:/a:apache:tomcat
inventory component get C-001
inventory component set C-001 version 8.5.63
inventory component unset C-001 version
inventory list --kind inventory-observation
inventory show C-001
```

A hand-added component is verified by default; `--unverified` leaves it for
review. A component's current identity is computed from its source sightings
and the person's overrides every time it is read, so the stored component does
not copy the scanner's value. `component get` and `show` also print the
derived to-do state and any disagreement between sources.

Run `scripts/check.sh` before finishing. It checks the public boundary,
documentation links, shell syntax, and `gofmt`, `go build`, `go vet` and the Go
tests.

## Status

- Step 6.1: repository created from the isolated skeleton and the stored-model
  ADR accepted.
- Step 6.2: six record kinds and their validation, the atomic JSON Lines
  store, the model projection and review rules, basic asset and component
  commands, hand-written ADR fixtures and Go tests.
- Branch `rebuild` is the integration branch. The repository has no remote.
