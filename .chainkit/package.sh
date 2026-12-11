# shellcheck shell=bash
# Sourced by chainkit's shared release and install scripts.
# shellcheck disable=SC2034
package_name=assetlist
# shellcheck disable=SC2034
package_strip_v=1
# shellcheck disable=SC2034
package_version_var=github.com/astr4liteEx/assetlist/internal/app.Version
# The inventory command and its TUI share one version and one archive.
# shellcheck disable=SC2034
package_builds=("bin/assetlist=./cmd/assetlist")
# shellcheck disable=SC2034
package_files=("README.md=README.md" "LICENSE=LICENSE" "schema=schema")

package_stage() {
	local stage=$1 version=$3 arch=$4
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
		go -C tui build -trimpath -buildvcs=false \
		-ldflags "-s -w -buildid= -X main.version=$version" \
		-o "$stage/bin/assetlist-tui" ./cmd/assetlist-tui
	chmod 755 "$stage/bin/assetlist-tui"
	find "$stage" -type d -exec chmod 755 {} +
}

# One archive and one version for the inventory command and its TUI. The
# shared installer cannot build a nested module, so this hook builds both from
# source or copies both from an archive.
package_install() {
	local bindir=${PREFIX:-$HOME/.local}/bin selected=() root=$root version tmp
	while (($#)); do
		case $1 in
		--root) shift 2 ;;
		--root=*) shift ;;
		--bin-dir)
			bindir=${2:?--bin-dir needs a directory}
			shift 2
			;;
		--prefix)
			bindir=${2:?--prefix needs a directory}/bin
			shift 2
			;;
		--*) echo "install.sh: unknown argument $1" >&2; return 2 ;;
		*) selected+=("$1"); shift ;;
		esac
	done
	for wanted in "${selected[@]}"; do
		case $wanted in assetlist | assetlist-tui) ;; *)
			echo "install.sh: unknown binary: $wanted" >&2
			return 2
			;;
		esac
	done
	mkdir -p "$bindir"
	if [ -f "$root/go.mod" ]; then
		version=$(git -C "$root" describe --tags --always --dirty --match 'v*' 2>/dev/null || echo dev)
		version=${version#v}
		tmp=$(mktemp -d)
		trap 'rm -rf "$tmp"' RETURN
		CGO_ENABLED=0 GOOS=linux go -C "$root" build -trimpath \
			-ldflags "-s -w -X github.com/astr4liteEx/assetlist/internal/app.Version=$version" \
			-o "$tmp/assetlist" ./cmd/assetlist
		CGO_ENABLED=0 GOOS=linux go -C "$root/tui" build -trimpath \
			-ldflags "-s -w -X main.version=$version" \
			-o "$tmp/assetlist-tui" ./cmd/assetlist-tui
		for binary in "$tmp"/*; do
			[ -x "$binary" ] || continue
			name=${binary##*/}
			if ((${#selected[@]})) && [[ " ${selected[*]} " != *" $name "* ]]; then
				continue
			fi
			install -m 0755 "$binary" "$bindir/"
			echo "installed $name to $bindir"
		done
	else
		for name in assetlist assetlist-tui; do
			if ((${#selected[@]})) && [[ " ${selected[*]} " != *" $name "* ]]; then
				continue
			fi
			[ -x "$root/bin/$name" ] || { echo "install.sh: missing executable bin/$name" >&2; return 1; }
			install -m 0755 "$root/bin/$name" "$bindir/"
			echo "installed $name to $bindir"
		done
	fi
}
