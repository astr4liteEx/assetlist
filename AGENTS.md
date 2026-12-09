# Agent notes

- Follow chainkit's `docs/protocol.md` and `docs/style.md`. The command is a
  filter where its help says so, and passes `problem` records and the upstream
  exit code on.
- Domain terms are in this repository's docs; decisions are in `docs/adr/`.
- Never commit real scans, inventories, scan-derived records, tokens or client
  data. Fixtures must be hand-written and use documentation addresses.
- The inventory manager is the only writer of its project inventory. Other
  tools use its public commands and records; `assetcycle` never opens the file.
- Run `scripts/check.sh` before finishing, once it exists. Tests use
  hand-written fixtures, never a real scan.
- Hardware models may contain asset identifiers: require explicit review
  before a model is sent to a knowledge source.
