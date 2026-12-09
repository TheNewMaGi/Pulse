#!/usr/bin/env bash
# Update Pulse to the newest version in the repository.
#
#   sudo pulse-update
#
# It pulls the source, builds a new binary, replaces the page files and
# restarts the service. The config and the database are left alone.
set -euo pipefail

PREFIX=/opt/pulse
SRC="${PULSE_SRC:-$PREFIX/src}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"

# Run from a checkout, or from /usr/local/bin after the install.
if [ -f "$HERE/go.mod" ] && [ -d "$HERE/cmd/pulse" ]; then
  SRC="$HERE"
fi

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run it as root: sudo pulse-update"
[ -d "$SRC/.git" ] || die "no git checkout in $SRC; run the installer again"
export PATH="$PATH:/usr/local/go/bin"
command -v go >/dev/null 2>&1 || die "Go is missing; run the installer again"

cd "$SRC"
git pull --ff-only

say "Building..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$PREFIX/pulse.new" ./cmd/pulse
install -m 755 "$PREFIX/pulse.new" "$PREFIX/pulse"
rm -f "$PREFIX/pulse.new"

rm -rf "$PREFIX/web.new"
cp -a "$SRC/web" "$PREFIX/web.new"
rm -rf "$PREFIX/web"
mv "$PREFIX/web.new" "$PREFIX/web"
chmod -R a+rX "$PREFIX/web"

systemctl restart pulse
sleep 1
systemctl is-active --quiet pulse || {
  journalctl -u pulse -n 20 --no-pager || true
  die "Pulse did not start after the update"
}

say "Pulse updated to $(git rev-parse --short HEAD)."
