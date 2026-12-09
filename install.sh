#!/usr/bin/env bash
# Pulse installer for Ubuntu 22.04 and Debian 12.
#
#   sudo bash install.sh
#
# It asks for the login name, the password, the port and, if you want it, a
# domain for HTTPS. Then it installs Go if it is missing, builds Pulse, writes
# the config, sets up the service and starts it.
#
# A second run keeps the settings in /etc/pulse/config.json that it does not
# ask about, such as the alert limits.
#
# Environment overrides for unattended installs:
#   PULSE_USER  PULSE_PASSWORD  PULSE_PORT  PULSE_DOMAIN  PULSE_EMAIL
#   PULSE_REPO
set -euo pipefail

REPO="${PULSE_REPO:-https://github.com/TheNewMaGi/Pulse.git}"
PREFIX=/opt/pulse
SRC="$PREFIX/src"
ETC=/etc/pulse/config.json
UNIT=/etc/systemd/system/pulse.service
SVC_USER=pulse
MIN_PASSWORD=8

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

SCRIPT_DIR=""
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]:-}" ]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi

[ "$(id -u)" -eq 0 ] || die "run this script as root: sudo bash install.sh"

OLD_USER="admin"
OLD_PORT="8090"
HAVE_CONFIG=0
if [ -f "$ETC" ]; then
  HAVE_CONFIG=1
  OLD_USER="$(jq -r '.user // "admin"' "$ETC" 2>/dev/null || echo admin)"
  OLD_PORT="$(jq -r '.port // 0' "$ETC" 2>/dev/null || echo 0)"
  if [ -z "$OLD_PORT" ] || [ "$OLD_PORT" = "0" ]; then
    OLD_PORT=8090
  fi
fi

# ---------------------------------------------------------------- questions --
USER_NAME="${PULSE_USER:-}"
if [ -z "$USER_NAME" ]; then
  read -rp "Login name [$OLD_USER]: " USER_NAME || true
  USER_NAME="${USER_NAME:-$OLD_USER}"
fi
[[ $USER_NAME =~ ^[A-Za-z0-9._-]+$ ]] || die "the login name may use letters, digits, dot, dash and underscore"

PASSWORD="${PULSE_PASSWORD:-}"
if [ -z "$PASSWORD" ]; then
  [ -t 0 ] || die "no terminal to ask for the password; set PULSE_PASSWORD"
  while :; do
    if [ "$HAVE_CONFIG" = 1 ]; then
      read -rsp "Password (empty keeps the current one): " PASSWORD; echo
      [ -z "$PASSWORD" ] && break
    else
      read -rsp "Password (at least $MIN_PASSWORD characters): " PASSWORD; echo
    fi
    if [ "${#PASSWORD}" -lt "$MIN_PASSWORD" ]; then
      say "Too short."
      continue
    fi
    read -rsp "Password again: " PASSWORD2; echo
    if [ "$PASSWORD" != "$PASSWORD2" ]; then
      say "The two passwords differ."
      continue
    fi
    break
  done
  unset PASSWORD2
fi
if [ -n "$PASSWORD" ] && [ "${#PASSWORD}" -lt "$MIN_PASSWORD" ]; then
  die "the password needs at least $MIN_PASSWORD characters"
fi
[ -n "$PASSWORD" ] || [ "$HAVE_CONFIG" = 1 ] || die "a password is needed"

PORT="${PULSE_PORT:-}"
if [ -z "$PORT" ]; then
  read -rp "Port [$OLD_PORT]: " PORT || true
  PORT="${PORT:-$OLD_PORT}"
fi
[[ $PORT =~ ^[0-9]+$ ]] && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || die "the port must be a number from 1 to 65535"

DOMAIN="${PULSE_DOMAIN:-}"
if [ -z "$DOMAIN" ]; then
  read -rp "Domain for HTTPS (empty for plain http): " DOMAIN || true
fi
EMAIL="${PULSE_EMAIL:-}"
if [ -n "$DOMAIN" ] && [ -z "$EMAIL" ]; then
  read -rp "Email for the certificate (empty is fine): " EMAIL || true
fi

BIND=0.0.0.0
if [ -n "$DOMAIN" ]; then
  BIND=127.0.0.1
fi

# ------------------------------------------------------------------- system --
say "Installing packages..."
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ca-certificates curl git jq >/dev/null

go_ok() {
  command -v go >/dev/null 2>&1 || return 1
  local v major minor
  v="$(go version | awk '{print $3}' | sed 's/^go//')"
  major="${v%%.*}"
  minor="${v#*.}"
  minor="${minor%%.*}"
  [ "$major" -gt 1 ] || { [ "$major" -eq 1 ] && [ "$minor" -ge 22 ]; }
}

install_go() {
  local arch ver tmp url
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die "unsupported CPU: $(uname -m)" ;;
  esac
  ver="$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -1)"
  [ -n "$ver" ] || die "cannot read the newest Go version from go.dev"
  tmp="$(mktemp -d)"
  url="https://go.dev/dl/${ver}.linux-${arch}.tar.gz"
  say "Downloading $ver..."
  if ! curl -fsSL "$url" -o "$tmp/go.tgz"; then
    say "go.dev is blocked, trying the mirror..."
    curl -fsSL "https://mirrors.aliyun.com/golang/${ver}.linux-${arch}.tar.gz" -o "$tmp/go.tgz" ||
      die "the download failed; get the tarball another way and copy it to /tmp"
  fi
  tar -tzf "$tmp/go.tgz" >/dev/null 2>&1 || die "the download is not a tarball (a proxy returned a page)"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$tmp/go.tgz"
  rm -rf "$tmp"
  export PATH="/usr/local/go/bin:$PATH"
}

if go_ok; then
  say "Go is present: $(go version)"
else
  say "Go is missing or too old. Installing it."
  install_go
  go_ok || die "Go still does not run after the install"
fi

# ------------------------------------------------------------------- source --
if [ -n "$SCRIPT_DIR" ] && [ -f "$SCRIPT_DIR/go.mod" ]; then
  say "Using the source in $SCRIPT_DIR"
  if [ "$(cd "$SCRIPT_DIR" && pwd -P)" != "$(cd "$SRC" 2>/dev/null && pwd -P || echo -)" ]; then
    mkdir -p "$SRC"
    cp -a "$SCRIPT_DIR/." "$SRC/"
  fi
elif [ -d "$SRC/.git" ]; then
  say "Updating the source in $SRC"
  git -C "$SRC" pull --ff-only
else
  say "Downloading the source to $SRC"
  rm -rf "$SRC"
  mkdir -p "$(dirname "$SRC")"
  git clone --depth 1 "$REPO" "$SRC"
fi
[ -d "$SRC/cmd/pulse" ] || die "no source found in $SRC"

say "Building..."
(cd "$SRC" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$PREFIX/pulse.new" ./cmd/pulse)
install -m 755 "$PREFIX/pulse.new" "$PREFIX/pulse"
rm -f "$PREFIX/pulse.new"

rm -rf "$PREFIX/web"
cp -a "$SRC/web" "$PREFIX/web"
chmod -R a+rX "$PREFIX/web"

# --------------------------------------------------------------- account ----
id "$SVC_USER" >/dev/null 2>&1 ||
  useradd --system --home-dir /var/lib/pulse --shell /usr/sbin/nologin "$SVC_USER"

HASH=""
if [ -n "$PASSWORD" ]; then
  HASH="$(printf '%s' "$PASSWORD" | "$PREFIX/pulse" -hash-password)"
  [ -n "$HASH" ] || die "the password could not be hashed"
fi

install -d -m 755 /etc/pulse
if [ "$HAVE_CONFIG" = 1 ]; then
  cp -a "$ETC" "$ETC.bak.$(date +%Y%m%d%H%M%S)"
  if [ -n "$HASH" ]; then
    jq --arg u "$USER_NAME" --argjson p "$PORT" --arg h "$HASH" --arg b "$BIND" \
      '.user=$u | .port=$p | .password_hash=$h | .bind=$b' "$ETC" >"$ETC.new"
  else
    jq --arg u "$USER_NAME" --argjson p "$PORT" --arg b "$BIND" \
      '.user=$u | .port=$p | .bind=$b' "$ETC" >"$ETC.new"
  fi
  mv "$ETC.new" "$ETC"
else
  [ -n "$HASH" ] || die "a password is needed for the first install"
  {
    printf '{\n'
    printf '  "bind": "%s",\n' "$BIND"
    printf '  "port": %s,\n' "$PORT"
    printf '  "db_file": "/var/lib/pulse/pulse.db",\n'
    printf '  "web_dir": "/opt/pulse/web",\n'
    printf '  "user": "%s",\n' "$USER_NAME"
    printf '  "password_hash": "%s",\n' "$HASH"
    printf '  "alerts": {"disk_percent": 90, "cooldown_minutes": 30}\n'
    printf '}\n'
  } >"$ETC"
fi
chown root:"$SVC_USER" "$ETC"
chmod 640 "$ETC"
unset PASSWORD HASH

# ---------------------------------------------------------------- service ---
if [ -f "$SRC/pulse.service" ]; then
  install -m 644 "$SRC/pulse.service" "$UNIT"
else
  cat >"$UNIT" <<'UNITFILE'
[Unit]
Description=Pulse VPS monitor
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=pulse
Group=pulse
WorkingDirectory=/opt/pulse
ExecStart=/opt/pulse/pulse -config /etc/pulse/config.json
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectControlGroups=true
RestrictSUIDSGID=true
ReadWritePaths=/var/lib/pulse
StateDirectory=pulse
StateDirectoryMode=0750
MemoryMax=96M
CPUQuota=25%

[Install]
WantedBy=multi-user.target
UNITFILE
fi

for helper in update backup restore uninstall; do
  if [ -f "$SRC/$helper.sh" ]; then
    install -m 755 "$SRC/$helper.sh" "/usr/local/bin/pulse-$helper"
  fi
done

if [ -z "$DOMAIN" ] && ss -ltnH 2>/dev/null | grep -q ":$PORT "; then
  say "Warning: port $PORT is already in use by another program."
fi

systemctl daemon-reload
systemctl enable pulse >/dev/null 2>&1 || true
systemctl restart pulse
sleep 2
if ! systemctl is-active --quiet pulse; then
  journalctl -u pulse -n 20 --no-pager || true
  die "Pulse did not start. The log above shows why."
fi

# ------------------------------------------------------------------- https ---
if [ -n "$DOMAIN" ]; then
  say "Setting up nginx and HTTPS for $DOMAIN..."
  apt-get install -y -qq nginx certbot python3-certbot-nginx >/dev/null
  cat >/etc/nginx/sites-available/pulse <<'NGINX'
server {
    listen 80;
    listen [::]:80;
    server_name __DOMAIN__;

    location / {
        proxy_pass http://127.0.0.1:__PORT__;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 1h;
    }

    location /api/stream {
        proxy_pass http://127.0.0.1:__PORT__;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
NGINX
  sed -i "s/__DOMAIN__/$DOMAIN/g; s/__PORT__/$PORT/g" /etc/nginx/sites-available/pulse
  ln -sf /etc/nginx/sites-available/pulse /etc/nginx/sites-enabled/pulse
  if nginx -t >/dev/null 2>&1; then
    systemctl reload nginx
  else
    say "Warning: nginx rejected the site file. Check /etc/nginx/sites-available/pulse."
  fi
  if [ -n "$EMAIL" ]; then
    certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos -m "$EMAIL" --redirect || true
  else
    certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --register-unsafely-without-email --redirect || true
  fi
  if command -v ufw >/dev/null 2>&1; then
    ufw allow 80/tcp >/dev/null 2>&1 || true
    ufw allow 443/tcp >/dev/null 2>&1 || true
  fi
fi

IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
if [ -n "$DOMAIN" ]; then
  ADDR="https://$DOMAIN"
else
  ADDR="http://${IP:-YOUR-SERVER-IP}:$PORT"
fi

say ""
say "Pulse is running."
say "  Address: $ADDR"
say "  Login:   $USER_NAME"
say "  Config:  $ETC"
say "  Logs:    journalctl -u pulse -f"
say "  Update:  sudo pulse-update"
say "  Backup:  sudo pulse-backup"
say "  Remove:  sudo pulse-uninstall"
say ""
if [ -z "$DOMAIN" ]; then
  say "If a firewall is on, open the port:"
  say "  sudo ufw allow $PORT/tcp"
fi
