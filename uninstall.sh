#!/usr/bin/env bash
# Remove Pulse from this server.
#
#   sudo pulse-uninstall
#
# It asks about the history before it deletes anything.
set -euo pipefail

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run it as root: sudo pulse-uninstall"

ANSWER=""
read -rp "Delete the database and history in /var/lib/pulse as well? [y/N]: " ANSWER || true
case "$ANSWER" in
  y | Y | yes) KEEP=0 ;;
  *) KEEP=1 ;;
esac

say "Stopping the service..."
systemctl stop pulse 2>/dev/null || true
systemctl disable pulse >/dev/null 2>&1 || true
rm -f /etc/systemd/system/pulse.service
systemctl daemon-reload

if [ -f /etc/nginx/sites-available/pulse ]; then
  rm -f /etc/nginx/sites-enabled/pulse /etc/nginx/sites-available/pulse
  nginx -t >/dev/null 2>&1 && systemctl reload nginx 2>/dev/null || true
  say "Removed the nginx site."
fi

rm -rf /opt/pulse
for helper in update backup restore uninstall; do
  rm -f "/usr/local/bin/pulse-$helper"
done

if [ "$KEEP" = 0 ]; then
  rm -rf /var/lib/pulse /etc/pulse
  say "Deleted the config and the history."
else
  say "Kept /etc/pulse and /var/lib/pulse."
fi

id pulse >/dev/null 2>&1 && userdel pulse 2>/dev/null || true

say "Pulse is removed."
