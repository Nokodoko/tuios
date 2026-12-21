#!/usr/bin/env bash
# Build this checkout's HEAD and put it on every host of the fleet, so they
# all run one commit. Run it on monty, from a clean tree.
#
#   scripts/fleet-deploy.sh            every host
#   scripts/fleet-deploy.sh max m1     only these
#
# monty and lewis take the x86_64 build in ~/.local/bin, max and m1 the
# linux/arm64 build in /usr/local/bin, and pixel builds its own in Termux from
# ~/src/tuios. Each running daemon is upgraded live, which keeps its panes, and
# its open clients follow because the version names the commit. A host that
# does not answer is reported and the rest go on.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
[ -z "$(git status --porcelain)" ] || { echo "the tree has uncommitted work: commit it first" >&2; exit 1; }

rev=$(git rev-parse HEAD)
version=dev+${rev:0:12}
ldflags="-s -w -X main.builtBy=fleet-deploy -X main.commit=$rev -X main.date=$(date -u +%Y-%m-%dT%H:%M:%SZ) -X main.version=$version"
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

hosts=("$@")
[ ${#hosts[@]} -gt 0 ] || hosts=(monty lewis max m1 pixel)

build() {
	[ -f "$out/tuios-$1" ] && return
	echo "==> build $1"
	GOFLAGS="$(scripts/goflags.sh)" CGO_ENABLED=0 GOARCH=$1 go build -trimpath -ldflags "$ldflags" -o "$out/tuios-$1" ./cmd/tuios
}

# The commands that swap the binary in and upgrade the daemon, run on the host.
# $1 is the new binary, $2 the destination, $3 "sudo" where root owns it.
swap='
new=$1 dest=$2 sudo=${3:-}
if [ -n "$sudo" ]; then
	sudo -n install -o root -g root -m 755 "$new" "$dest.new" && sudo -n mv "$dest.new" "$dest" && rm -f "$new"
else
	chmod 755 "$new" && mv "$new" "$dest"
fi
if pgrep -f "tuios daemon" >/dev/null; then
	timeout 60 "$dest" daemon upgrade --binary "$dest" 2>&1 | tail -1
fi
"$dest" --version | head -1
'

# helpers puts the programs tuios runs by name in the host's ~/.local/bin:
# tuios-mail-open, which the mail feed's enter runs, and tuios-youtube, which
# the YouTube feeds run.
helpers() {
	local h
	for h in tuios-mail-open tuios-youtube; do
		scp -q "scripts/$h" "$1:.local/bin/.$h.new" &&
			ssh "$1" "chmod 755 ~/.local/bin/.$h.new && mv ~/.local/bin/.$h.new ~/.local/bin/$h" ||
			failed+=("$1 ($h)")
	done
}

failed=()
for host in "${hosts[@]}"; do
	echo "==> $host"
	case $host in
	monty)
		build amd64
		cp "$out/tuios-amd64" /home/n0ko/.local/bin/.tuios.new
		HOME=/home/n0ko XDG_CONFIG_HOME=/home/n0ko/.config bash -c "$swap" _ /home/n0ko/.local/bin/.tuios.new /home/n0ko/.local/bin/tuios || failed+=("$host")
		install -m 755 scripts/tuios-mail-open /home/n0ko/.local/bin/tuios-mail-open
		install -m 755 scripts/tuios-youtube /home/n0ko/.local/bin/tuios-youtube
		;;
	lewis)
		build amd64
		scp -q "$out/tuios-amd64" "$host:.local/bin/.tuios.new" &&
			ssh "$host" bash -c "'$swap'" _ '$HOME/.local/bin/.tuios.new' '$HOME/.local/bin/tuios' || failed+=("$host")
		helpers "$host"
		;;
	max | m1)
		build arm64
		scp -q "$out/tuios-arm64" "$host:/tmp/tuios.new" &&
			ssh "$host" bash -c "'$swap'" _ /tmp/tuios.new /usr/local/bin/tuios sudo || failed+=("$host")
		helpers "$host"
		;;
	pixel)
		git archive HEAD | ssh "$host" 'rm -rf ~/src/tuios && mkdir -p ~/src/tuios && tar -x -C ~/src/tuios' &&
			ssh "$host" "cd ~/src/tuios && GOFLAGS=\"\$(sh scripts/goflags.sh)\" CGO_ENABLED=0 go build -trimpath -ldflags '$ldflags' -o \$PREFIX/bin/.tuios.new ./cmd/tuios && mv \$PREFIX/bin/.tuios.new \$PREFIX/bin/tuios && tuios --version | head -1" || failed+=("$host")
		;;
	*)
		echo "no recipe for $host" >&2
		failed+=("$host")
		;;
	esac
done

if [ ${#failed[@]} -gt 0 ]; then
	echo "not deployed: ${failed[*]}" >&2
	exit 1
fi
echo "every host runs $version"
