#!/usr/bin/env bash
# Save the settings and the history in one file.
#
#   sudo pulse-backup [FOLDER]
#
# The service stops for a moment, so the SQLite files are quiet and the copy is
# consistent. It starts again at the end.
set -euo pipefail

DEST="${1:-/var/backups}"
say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run it as root: sudo pulse-backup"
[ -f /etc/pulse/config.json ] || die "no config in /etc/pulse; is Pulse installed?"
[ -d /var/lib/pulse ] || die "no data in /var/lib/pulse"

mkdir -p "$DEST"
FILE="$DEST/pulse-$(date +%Y%m%d-%H%M%S).tar.gz"

STOPPED=0
if systemctl is-active --quiet pulse 2>/dev/null; then
  systemctl stop pulse
  STOPPED=1
fi

tar -czf "$FILE" -C / etc/pulse var/lib/pulse

if [ "$STOPPED" = 1 ]; then
  systemctl start pulse
fi

SIZE="$(du -h "$FILE" | awk '{print $1}')"
say "Backup written: $FILE ($SIZE)"
say "Put it back with: sudo pulse-restore $FILE"
