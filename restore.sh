#!/usr/bin/env bash
# Put back a file made by pulse-backup.
#
#   sudo pulse-restore FILE.tar.gz
set -euo pipefail

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run it as root: sudo pulse-restore FILE"
FILE="${1:-}"
[ -n "$FILE" ] || die "usage: sudo pulse-restore FILE.tar.gz"
[ -f "$FILE" ] || die "no such file: $FILE"
tar -tzf "$FILE" >/dev/null 2>&1 || die "$FILE is not a tar.gz file"

if systemctl is-active --quiet pulse 2>/dev/null; then
  systemctl stop pulse
fi

tar -xzf "$FILE" -C /

if [ -f /etc/pulse/config.json ]; then
  chown root:pulse /etc/pulse/config.json 2>/dev/null || true
  chmod 640 /etc/pulse/config.json
fi
if [ -d /var/lib/pulse ]; then
  chown -R pulse:pulse /var/lib/pulse 2>/dev/null || true
fi

systemctl start pulse || die "the files are back, but the service did not start"
sleep 1
systemctl is-active --quiet pulse && say "Restored and running."
