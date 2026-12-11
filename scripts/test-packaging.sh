#!/usr/bin/env bash
# Exercise both Linux archives and both installation paths without tagging or
# publishing. The inventory and TUI share the archive's version identity.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
cd "$root"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

scripts/release.sh --snapshot --output "$tmp/one" >/dev/null
(umask 077; scripts/release.sh --snapshot --output "$tmp/two" >/dev/null)
for name in SHA256SUMS assetlist_snapshot_linux_amd64.tar.gz \
	assetlist_snapshot_linux_arm64.tar.gz; do
	cmp "$tmp/one/$name" "$tmp/two/$name"
done
(cd "$tmp/one" && sha256sum -c SHA256SUMS >/dev/null)
for arch in amd64 arm64; do
	name="assetlist_snapshot_linux_$arch"
	tar -tzf "$tmp/one/$name.tar.gz" >"$tmp/contents"
	for entry in bin/assetlist bin/assetlist-tui install.sh \
		.chainkit/package.sh README.md LICENSE schema/inventory-summary.schema.json; do
		grep -Fx "$name/$entry" "$tmp/contents" >/dev/null
	done
	mkdir -p "$tmp/unpacked-$arch"
	tar -xzf "$tmp/one/$name.tar.gz" -C "$tmp/unpacked-$arch"
done

arch=$(go env GOARCH)
case $arch in amd64 | arm64) ;; *) echo "unsupported test architecture: $arch" >&2; exit 1 ;; esac
archive="$tmp/unpacked-$arch/assetlist_snapshot_linux_$arch"
PREFIX="$tmp/archive-prefix" bash "$archive/install.sh" >/dev/null
for binary in assetlist assetlist-tui; do
	[ -x "$tmp/archive-prefix/bin/$binary" ] || { echo "archive missing $binary" >&2; exit 1; }
done
case $("$tmp/archive-prefix/bin/assetlist" version --json) in
*'"version":"snapshot"'*) ;;
*) echo "archive assetlist version" >&2; exit 1 ;;
esac
[ "$("$tmp/archive-prefix/bin/assetlist-tui" --version)" = "snapshot" ] || { echo "archive assetlist-tui version" >&2; exit 1; }
case $("$tmp/archive-prefix/bin/assetlist" --describe) in
*'"version":"snapshot"'*) ;;
*) echo "archive assetlist --describe version" >&2; exit 1 ;;
esac
case $("$tmp/archive-prefix/bin/assetlist-tui" --describe) in
*'"version":"snapshot"'*) ;;
*) echo "archive assetlist-tui --describe version" >&2; exit 1 ;;
esac

PREFIX="$tmp/source-prefix" scripts/install.sh >/dev/null
for binary in assetlist assetlist-tui; do
	[ -x "$tmp/source-prefix/bin/$binary" ] || { echo "source install missing $binary" >&2; exit 1; }
done
v=$("$tmp/source-prefix/bin/assetlist-tui" --version)
d=$("$tmp/source-prefix/bin/assetlist-tui" --describe | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')
if [ -z "$v" ] || [ "$v" != "$d" ]; then
	echo "source TUI identity differs: $v / $d" >&2
	exit 1
fi
