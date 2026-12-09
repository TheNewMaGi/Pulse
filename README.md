# Pulse

A small, self-hosted monitor for one Ubuntu VPS. It shows CPU, memory, swap and
network use with history, in a soft, quiet panel.

One Go binary reads `/proc`, keeps history in one SQLite file, and serves the
page, the JSON API and a live stream.

![Pulse, light theme](docs/screenshots/desktop-light.png)

The page gets its numbers from the API and the live stream. Nothing is drawn
from sample data.

## What it shows

- CPU use, load average and core count.
- Memory and swap use.
- Per-interface download and upload speed, with 1 h, 6 h, 24 h and 7 d history.
- Traffic per hour for the last 24 hours.
- Interface list with address, state and current speed.
- Light and dark theme, phone layout.

No chart library and no external code in the page. The charts are hand-drawn
SVG.

## Screenshots

Dark theme, 1440 px:

![Pulse, dark theme](docs/screenshots/desktop-dark.png)

Phone, 390 px:

![Pulse on a phone](docs/screenshots/phone-light.png)

## How it works

- A Go service samples `/proc` every 2 seconds.
- Samples go into SQLite. Raw samples are kept for 24 hours, 5 minute averages
  for 7 days, and hourly byte totals for 45 days.
- The API answers history questions at these resolutions: 1 h = 1 min,
  6 h = 5 min, 24 h = 15 min, 7 d = 2 h.
- `/api/stream` sends one event per sample, so the page can show live values
  without polling.
- The service needs about 16 MB of memory. It is one file, and it has no
  runtime to install.

## Install

One script does the work on Ubuntu 22.04 or Debian 12. It asks for the login
name, the password and the port:

```sh
git clone https://github.com/TheNewMaGi/Pulse.git
cd Pulse
sudo bash install.sh
```

It installs Go if it is missing, builds the binary, creates the `pulse` user,
writes `/etc/pulse/config.json`, installs the systemd unit and starts the
service. At the end it prints the address and the port.

Open `http://YOUR-SERVER-IP:PORT` and sign in. If a firewall is on, open the
port:

```sh
sudo ufw allow 8090/tcp
```

### Update

```sh
sudo pulse-update
```

It pulls the newest code, builds it, replaces the page files and restarts the
service. The config and the database stay as they are. If the command is
missing, run `sudo bash update.sh` in the checkout.

## Manual install on Ubuntu 22.04

Use this if the script does not fit your server.

The service runs as its own user. It listens on `0.0.0.0` and port `8090`, as
set in `/etc/pulse/config.json`. The login page protects it. For HTTPS, put
nginx in front of it (see below).

### 1. Get Go

The `golang-go` package in Ubuntu 22.04 is too old. Run this one line. It asks
Go for the newest release, downloads it, checks the file, then installs it:

```sh
VER=$(curl -fsSL https://go.dev/VERSION?m=text | head -1) && curl -fsSL "https://go.dev/dl/${VER}.linux-amd64.tar.gz" -o "/tmp/${VER}.tar.gz" && tar -tzf "/tmp/${VER}.tar.gz" >/dev/null && sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "/tmp/${VER}.tar.gz" && export PATH="$PATH:/usr/local/go/bin" && go version
```

The `-f` flag stops curl on an HTTP error. Without it, a blocked download
saves the HTML error page and `tar` says `not in gzip format`.

If `dl.google.com` is blocked on your network, use the mirror. Compare the
`sha256sum` of the file with the value on https://go.dev/dl before you extract
it:

```sh
VER=$(curl -fsSL https://go.dev/VERSION?m=text | head -1) && curl -fsSL "https://mirrors.aliyun.com/golang/${VER}.linux-amd64.tar.gz" -o "/tmp/${VER}.tar.gz" && tar -tzf "/tmp/${VER}.tar.gz" >/dev/null && sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "/tmp/${VER}.tar.gz" && export PATH="$PATH:/usr/local/go/bin" && go version
```

Go 1.22 or newer is enough. A new shell needs the PATH line again. To keep it,
write `export PATH=$PATH:/usr/local/go/bin` into `/etc/profile.d/go.sh`.

### 2. Build

```sh
git clone https://github.com/TheNewMaGi/Pulse.git
cd Pulse
go build -trimpath -ldflags="-s -w" -o pulse ./cmd/pulse
```

### 3. Install the files

```sh
sudo useradd --system --home-dir /var/lib/pulse --shell /usr/sbin/nologin pulse
sudo mkdir -p /opt/pulse /etc/pulse
sudo cp pulse /opt/pulse/
sudo cp -r web /opt/pulse/
sudo chmod 755 /opt/pulse/pulse
sudo cp config.example.json /etc/pulse/config.json
sudo chown root:pulse /etc/pulse/config.json
sudo chmod 640 /etc/pulse/config.json
sudo cp pulse.service /etc/systemd/system/
```

Check the user exists. The service cannot start without it:

```sh
id pulse
```

The config holds the password hash, so only root and the `pulse` group may read
it. The service reads it as `pulse`, so `chmod 600` with owner `root` locks the
service out.

### 4. Set the password

```sh
read -rsp "Password: " PW; echo
printf '%s' "$PW" | ./pulse -hash-password
```

Copy the printed line into `password_hash` in `/etc/pulse/config.json`.
The default user name is `admin`; change `user` if you want another name.

### 5. Start it

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now pulse
journalctl -u pulse -f
```

Check it on the server:

```sh
curl -s http://127.0.0.1:8090/api/system
```

Address and port live in `/etc/pulse/config.json`:

```json
"bind": "0.0.0.0",
"port": 8090
```

`bind` is the address to listen on and `port` is the port. Open the port in
your firewall:

```sh
sudo ufw allow 8090/tcp
```

Then open `http://YOUR-SERVER-IP:8090`. If you use nginx, you can keep the
service off the public network with `"bind": "127.0.0.1"`.

`/var/lib/pulse` holds the database. The unit creates it and gives it to the
service user.

## HTTPS with nginx

```sh
sudo apt update
sudo apt install -y nginx certbot python3-certbot-nginx
```

`/etc/nginx/sites-available/pulse`:

```nginx
server {
    listen 80;
    server_name pulse.example.com;

    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

```sh
sudo ln -s /etc/nginx/sites-available/pulse /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
sudo certbot --nginx -d pulse.example.com
```

The login cookie is marked `Secure` when the request comes over HTTPS. Ten
wrong passwords from one address block the form for 15 minutes. Sessions live
in memory, so a service restart asks you to sign in again.

## Settings

One JSON file, `/etc/pulse/config.json`. An environment value wins over the
file.

| Key | Default | Meaning |
| --- | --- | --- |
| `bind` | `0.0.0.0:8080` | listen address: a host, or a host and port |
| `port` | `0` (off) | port; wins over a port inside `bind` |
| `db_file` | `pulse.db` | SQLite file |
| `web_dir` | `web` | folder with `index.html`; empty means no page |
| `sample_seconds` | `2` | sample interval; the stream sends one event per sample |
| `user` | `admin` | login name |
| `password_hash` | required | bcrypt hash, make it with `-hash-password` |
| `session_hours` | `168` | login lifetime |
| `ignore_interfaces` | `lo`, `docker`, `veth`, `br-`, ... | name prefixes to skip; `lo` is always skipped |
| `raw_hours` | `24` | keep raw samples this long |
| `five_min_days` | `7` | keep 5 minute averages this long |
| `hourly_days` | `45` | keep hourly byte totals this long |

Environment names: `PULSE_BIND`, `PULSE_PORT`, `PULSE_DB_FILE`,
`PULSE_WEB_DIR`, `PULSE_SAMPLE_SECONDS`.

## API

All calls need a login session, except `/login`.

| Call | Answer |
| --- | --- |
| `GET /api/system` | hostname, OS, uptime, cores, memory and swap totals |
| `GET /api/overview?range=1h\|6h\|24h\|7d` | cpu, ram and swap series, latest values, load |
| `GET /api/interfaces` | interfaces with address, state, speed, bytes today |
| `GET /api/network?iface=eth0&range=24h` | speed series in Mbps, current speed, 24 h totals |
| `GET /api/traffic/hourly?iface=eth0` | last 24 hourly buckets in MB |
| `GET /api/stream` | server-sent events, one `sample` event per interval |

A series point is `{"t": unix_seconds, "v": number}`.

Stream event:

```
event: sample
data: {"ts":1765312345,"cpu":7.4,"ram":41.2,"swap":3,"load1":0.62,"load5":0.48,"load15":0.41,
       "net":{"eth0":{"rx_bps":700000,"tx_bps":237500,"rx_bytes":1400000,"tx_bytes":475000}}}
```

## Project layout

```
cmd/pulse/main.go        start, sample loop, rollup loop, HTTP server
internal/collect/        /proc readers, interface list, rate calculation
internal/store/          SQLite schema, queries, rollup, retention
internal/api/            JSON handlers, login, live stream
web/index.html           the panel page
docs/screenshots/        the images in this file
config.example.json      settings
pulse.service            systemd unit
install.sh               the installer: asks for name, password and port
update.sh                becomes /usr/local/bin/pulse-update
```

## If the service will not start

`status=217/USER` and `Failed to determine user credentials` mean the `pulse`
user does not exist. Create it, then start the service again:

```sh
id pulse || sudo useradd --system --home-dir /var/lib/pulse --shell /usr/sbin/nologin pulse
sudo systemctl reset-failed pulse
sudo systemctl restart pulse
systemctl status pulse --no-pager
```

`status=203/EXEC` means systemd cannot run the program. Check the path and run
`sudo chmod 755 /opt/pulse/pulse`.

`status=200/CHDIR` means `/opt/pulse` does not exist.

A log line about the config file, or `permission denied`, means the service
cannot read it:

```sh
sudo chown root:pulse /etc/pulse/config.json
sudo chmod 640 /etc/pulse/config.json
sudo systemctl restart pulse
```

To stop the restart loop while you fix a fault:

```sh
sudo systemctl stop pulse
```

## Notes

- The service listens on all interfaces by default, and the login page is the
gate. Set `"bind": "127.0.0.1"` when nginx is in front of it.
- The collector reads `/proc/stat`, `/proc/meminfo`, `/proc/loadavg` and
  `/proc/net/dev`. Byte counters are compared with the last sample, so a
  counter reset (reboot, link reset) gives 0 and never a negative or huge
  value.
- SQLite runs in WAL mode. History uses one file plus a small side file.
- The unit limits the service with `MemoryMax=96M` and `CPUQuota=25%`.
