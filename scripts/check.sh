#!/bin/sh
# check.sh is what CI runs: the public boundary, documentation links, shell
# syntax and the Go module's format, build, vet and tests.
set -eu
cd "$(dirname "$0")/.."

fail() {
	printf 'FAIL: %s\n' "$*" >&2
	exit 1
}

echo "== repository boundary"
# The inventory is client data. No inventory, credentials or build output may
# be tracked in this public repository.
if tracked_ignored=$(git ls-files -ci --exclude-standard) && [ -n "$tracked_ignored" ]; then
	printf '%s\n' "$tracked_ignored" >&2
	fail "ignored files are tracked"
fi

private='(^|/)(inventory\.jsonl|assetlist\.jsonl|[^/]*\.(inventory|assetlist)\.jsonl|\.env(\..*)?|id_(rsa|dsa|ecdsa|ed25519)|[^/]*\.(pem|key|p12|pfx|sqlite|sqlite3|db))$|(^|/)(bin|dist)/'
if private_files=$(git ls-files | grep -E "$private") && [ -n "$private_files" ]; then
	printf '%s\n' "$private_files" >&2
	fail "client data, credentials or build output would be published"
fi

if secrets=$(git grep -I -n -E '(BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|AKIA[0-9A-Z]{16}|xox[baprs]-)' -- .); then
	printf '%s\n' "$secrets" >&2
	fail "a credential is tracked"
fi

if paths=$(git grep -I -n -E '(/home/[[:alnum:]_.-]+/|~/\.projects/)' -- .); then
	printf '%s\n' "$paths" >&2
	fail "a private workspace path is tracked"
fi

for pattern in 'assetlist.jsonl' '*.assetlist.jsonl'; do
	grep -Fxq "$pattern" .gitignore || fail ".gitignore does not ignore $pattern"
done

echo "== documentation"
for file in README.md AGENTS.md LICENSE .gitignore docs/adr/0001-stored-model.md \
	docs/import.md docs/summary.md schema/inventory-summary.schema.json \
	schema/inventory-component-view.schema.json scripts/check.sh; do
	[ -f "$file" ] || fail "missing $file"
done

adr=docs/adr/0001-stored-model.md
grep -q '^Status: accepted' "$adr" || fail "the stored-model ADR is not accepted"
for kind in inventory-asset inventory-component inventory-service \
	inventory-observation inventory-assessment inventory-scan; do
	grep -q "\`$kind\`" "$adr" || fail "the ADR does not name $kind"
done
grep -q 'one component kind' "$adr" || fail "the ADR does not decide one component kind"
grep -q 'Sightings' "$adr" || fail "the ADR has no sightings section"
grep -q 'append-only' "$adr" || fail "the ADR does not keep sightings append-only"
grep -q '^### Verification' "$adr" || fail "the ADR has no verification section"
grep -q 'scripts/check.sh' AGENTS.md || fail "AGENTS.md does not name scripts/check.sh"
grep -q -- '--coverage filtered' docs/import.md || fail "docs/import.md does not explain filtered coverage"
grep -q 'append-only' docs/import.md || fail "docs/import.md does not keep sightings append-only"
grep -q 'scope' docs/import.md || fail "docs/import.md does not cover report scope rows"
grep -q 'assetlist summary' README.md || fail "README.md does not name assetlist summary"

echo "== tui documentation"
grep -q '^# assetlist/tui$' tui/README.md || fail "tui/README.md has the wrong title"
grep -q -- '--assetlist' tui/README.md || fail "tui/README.md does not name --assetlist"
if grep -qE -- '--inventory([^a-z-]|$)|inventory/themes' README.md tui/README.md; then
	fail "the README still names the old TUI flag or theme path"
fi
for capture in tui/docs/captures/13-help.txt tui/docs/captures/14-palette.txt; do
	if grep -qE 'report-tui|Runs' "$capture"; then
		fail "$capture still speaks in report-tui's words"
	fi
done

echo "== summary schema"
PYTHONDONTWRITEBYTECODE=1 python3 - <<'PY'
import json
import sys

schema = json.load(open('schema/inventory-summary.schema.json'))
required = set(schema.get('required', []))
wanted = {'kind', 'schema_version', 'id', 'finding', 'product', 'version',
          'cves', 'unsupported', 'eol_date', 'targets'}
missing = wanted - required
if missing:
    print('summary schema lacks required columns: ' + ', '.join(sorted(missing)),
          file=sys.stderr)
    sys.exit(1)
if schema['properties']['kind'].get('const') != 'inventory-summary':
    print('summary schema kind is not inventory-summary', file=sys.stderr)
    sys.exit(1)
if schema.get('additionalProperties') is not True:
    print('summary schema does not keep unknown members', file=sys.stderr)
    sys.exit(1)

view = json.load(open('schema/inventory-component-view.schema.json'))
if view['properties']['kind'].get('const') != 'inventory-component':
    print('component view schema kind is not inventory-component', file=sys.stderr)
    sys.exit(1)
if view['properties']['view_version'].get('const') != 1:
    print('component view schema version is not 1', file=sys.stderr)
    sys.exit(1)
if 'view_version' not in view.get('required', []):
    print('component view schema does not require view_version', file=sys.stderr)
    sys.exit(1)
PY

# Every relative link in a tracked Markdown file must resolve, and every
# tracked page other than README.md must be linked from README.md or AGENTS.md.
PYTHONDONTWRITEBYTECODE=1 python3 - <<'PY'
import pathlib
import re
import subprocess
import sys

root = pathlib.Path('.')
pages = subprocess.check_output(
    ['git', 'ls-files', '*.md'], text=True
).splitlines()
linked = set()
problems = []
for name in pages:
    path = pathlib.Path(name)
    for target in re.findall(r'\]\(([^)]+)\)', path.read_text()):
        target = target.split('#', 1)[0].strip()
        if not target or '://' in target or target.startswith(('mailto:', '#')):
            continue
        if target.startswith('<') and target.endswith('>'):
            target = target[1:-1]
        resolved = (path.parent / target).resolve()
        if not resolved.exists():
            problems.append(f'{name}: missing link target {target}')
        linked.add(resolved)
for name in pages:
    if name in ('README.md', 'AGENTS.md'):
        continue
    if (root / name).resolve() not in linked:
        problems.append(f'{name}: not linked from README.md or AGENTS.md')
if problems:
    print('\n'.join(problems), file=sys.stderr)
    sys.exit(1)
PY

echo "== shellcheck"
if command -v shellcheck >/dev/null 2>&1; then
	shellcheck scripts/check.sh scripts/release.sh scripts/install.sh scripts/test-packaging.sh
else
	echo "shellcheck is not installed; skipped"
fi

echo "== code"
if [ -n "$(git ls-files '*.go')" ] && [ ! -f go.mod ]; then
	fail "Go files exist without a go.mod"
fi
if [ -f go.mod ]; then
	command -v go >/dev/null 2>&1 || fail "go.mod exists but go is not installed"
	unformatted=$(gofmt -l .)
	[ -z "$unformatted" ] || fail "not gofmt'd: $unformatted"
	go build ./...
	go vet ./...
	go test -count=1 ./...
else
	fail "the inventory module is missing"
fi

if [ -f tui/go.mod ]; then
	echo "== assetlist tui"
	if [ -f tui/scripts/capture_tmux.py ]; then
		python3 tui/scripts/capture_tmux.py --help >/dev/null
	fi
	unformatted=$(cd tui && gofmt -l .)
	[ -z "$unformatted" ] || fail "inventory/tui is not gofmt'd: $unformatted"
	(cd tui && go build ./... && go vet ./... && go test -count=1 ./...)
else
	fail "the inventory TUI module is missing"
fi

echo "== conformance"
runner=${CHAINKIT_CONFORMANCE:-../chainkit/conformance/conformance.py}
[ -f "$runner" ] || fail "chainkit conformance runner not found; set CHAINKIT_CONFORMANCE"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/assetlist" ./cmd/assetlist
(cd tui && go build -o "$tmp/assetlist-tui" ./cmd/assetlist-tui)
python3 "$runner" "$tmp/assetlist" --spec "${runner%/*}/specs/assetlist.json" --allow-blocked
python3 "$runner" "$tmp/assetlist-tui" --spec "${runner%/*}/specs/assetlist-tui.json" --allow-blocked

echo "== packaging"
scripts/test-packaging.sh

echo "all checks passed"
