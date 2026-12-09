# Pulse

A small, self-hosted monitor for one Ubuntu VPS. It shows CPU, memory, swap,
disk and network use with history, in a soft, quiet panel.

One Go binary reads `/proc`, keeps history in one SQLite file, and serves the
page, the JSON API and a live stream.

The page gets its numbers from the API and the live stream. Nothing is drawn
from sample data.

## What it shows

- CPU use, load average and core count.
- Memory and swap use.
- Disk use, free space and the inode count.
- The five processes with the most CPU use.
- Per-interface download and upload speed, with 1 h, 6 h, 24 h and 7 d history.
- Traffic per hour for the last 24 hours.
- Interface list with address, state and current speed.
- A badge that turns to **Stale** when the samples stop.
- Email or webhook alerts when a value passes a limit.
- A settings page: alert limits, email, Telegram and the password.
- A Telegram report on a timer, every 30 minutes by default.
- Light and dark theme, phone layout.

No chart library and no external code in the page. The charts are hand-drawn
SVG.

## Screenshots

Click an image to see it at full size. They come from a test server with demo
data.

| Light, 1440 px | Dark, 1440 px | Phone, 390 px |
| :---: | :---: | :---: |
| [<img src="docs/screenshots/desktop-light.png" width="360" alt="Pulse, light theme">](docs/screenshots/desktop-light.png) | [<img src="docs/screenshots/desktop-dark.png" width="360" alt="Pulse, dark theme">](docs/screenshots/desktop-dark.png) | [<img src="docs/screenshots/phone-light.png" width="150" alt="Pulse on a phone">](docs/screenshots/phone-light.png) |

## How it works

- A Go service samples `/proc` every 2 seconds.
- Samples go into SQLite. Raw samples are kept for 24 hours, 5 minute averages
  for 7 days, and hourly byte totals for 45 days.
- The API answers history questions at these resolutions: 1 h = 1 min,
  6 h = 5 min, 24 h = 15 min, 7 d = 2 h.
- `/api/stream` sends one event per sample, so the page can show live values
  without polling.
- A timer sends the Telegram report, and the settings page can change the timer
  and the alert limits while the service runs.
- The service needs about 16 MB of memory. It is one file, and it has no
  runtime to install.

## Install

One script does the work on Ubuntu 22.04 or Debian 12. It asks for the login
name, the password, the port and, if you want HTTPS, a domain:

```sh
git clone https://github.com/TheNewMaGi/Pulse.git
cd Pulse
sudo bash install.sh
```

It installs Go if it is missing, builds the binary, creates the `pulse` user,
writes `/etc/pulse/config.json`, installs the systemd unit and starts the
service. With a domain it also installs nginx and a Let's Encrypt certificate,
and the service listens on `127.0.0.1` only. At the end it prints the address.

A second run keeps the settings it does not ask about, such as the alert limits.

Open `http://YOUR-SERVER-IP:PORT` and sign in. If a firewall is on, open the
port:

```sh
sudo ufw allow 8090/tcp
```

### Settings in the page

Press the gear at the top right. The page can change:

- the alert limits, the quiet time and the webhook,
- the email server and address,
- the Telegram bot, the chat and the report interval,
- the login password,
- the interface the dashboard opens on and the hostname switch.

The **Mbps / MB/s** buttons in the Network card change the rate unit. The
choice is kept in the browser, not on the server.

The page saves at once. No restart is needed. What the page changes goes into
`/var/lib/pulse/settings.json`. The file from the installer,
`/etc/pulse/config.json`, stays as it is.

### Telegram report

1. Start a chat with **@BotFather** and send `/newbot`. It answers with a token.
2. Open your new bot and press **Start**.
3. Open `https://api.telegram.org/bot<TOKEN>/getUpdates` in a browser and copy
   the `chat.id` value.
4. Put the token and the chat id in the settings page, set the minutes, then
   press **Save**. Press **Send test** to check it.

A bot can only write to a chat that sent it a message first. The service waits
one full interval after a start, so a restart sends no message.

### Update

```sh
sudo pulse-update
```

It pulls the newest code, builds it, replaces the page files and restarts the
service. The config and the database stay as they are. If the command is
missing, run `sudo bash update.sh` in the checkout.

### Backup and restore

```sh
sudo pulse-backup                 # writes /var/backups/pulse-YYYYmmdd-HHMMSS.tar.gz
sudo pulse-backup /root/backups   # or a folder you pick
sudo pulse-restore /root/backups/pulse-20261209-120000.tar.gz
```

The config, the settings file and the database go into one compressed file. The
service stops for a moment during the copy, so the files are quiet.

### Remove

```sh
sudo pulse-uninstall
```

It asks before it deletes the history in `/var/lib/pulse`.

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

Two files:

- `/etc/pulse/config.json` holds the install values. The installer writes it.
- `/var/lib/pulse/settings.json` holds what the settings page changes. It wins
  over the first file.

An environment value wins over both.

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
| `interface` | `eth0` | interface the page shows first |
| `show_hostname` | `true` | show the host name in the header |
| `ignore_interfaces` | `lo`, `docker`, `veth`, `br-`, ... | name prefixes to skip; `lo` is always skipped |
| `raw_hours` | `24` | keep raw samples this long |
| `five_min_days` | `7` | keep 5 minute averages this long |
| `hourly_days` | `45` | keep hourly byte totals this long |
| `alerts.cpu_percent` | `0` (off) | send a message above this CPU use |
| `alerts.ram_percent` | `0` (off) | memory limit |
| `alerts.disk_percent` | `90` | disk limit |
| `alerts.iface_down` | `false` | send a message when an interface goes down |
| `alerts.cooldown_minutes` | `30` | the same alert stays quiet this long |
| `alerts.webhook_url` | empty | POST a JSON message to this URL |
| `alerts.smtp.host`, `.port`, `.user`, `.password`, `.from`, `.to` | empty, `587` | send the message by email |
| `telegram.bot_token` | empty | bot token from @BotFather |
| `telegram.chat_id` | empty | chat that gets the report |
| `telegram.every_minutes` | `30` | minutes between reports; `0` is off |

The alert block in `/etc/pulse/config.json`:

```json
"alerts": {
  "cpu_percent": 90,
  "ram_percent": 90,
  "disk_percent": 90,
  "cooldown_minutes": 30,
  "webhook_url": "https://example.com/hook",
  "smtp": { "host": "smtp.example.com", "port": 587, "user": "pulse@example.com",
            "password": "secret", "to": "you@example.com" }
}
```

A webhook gets `{"text": "Pulse on host: CPU is 93%, limit 90%", "host": "...", "alert": "cpu"}`.
The service checks the limits every 30 seconds.

The Telegram block: `"telegram": {"bot_token": "123:abc", "chat_id": "-100123", "every_minutes": 30}`.
The report is short plain text:

```
🖥️ Pulse — vps-fra-01
🔥 CPU 42.3% · load 0.62 / 0.48 / 0.41
🧠 Memory 59.1% (4.73 GB of 8.00 GB)
💧 Swap 12.5% (0.25 GB of 2.00 GB)
💾 Disk 39.2% (31.40 GB of 80.05 GB, free 45.29 GB)
🌐 eth0 ↓ 6.1 Mbps ↑ 2.2 Mbps
📊 24 h ↓ 39.20 GB ↑ 15.16 GB
⏱️ Up 43 days 1 h
```

Environment names: `PULSE_BIND`, `PULSE_PORT`, `PULSE_DB_FILE`,
`PULSE_WEB_DIR`, `PULSE_SAMPLE_SECONDS`.

## API

All calls need a login session, except `/login`.

| Call | Answer |
| --- | --- |
| `GET /api/system` | hostname, OS, uptime, cores, memory, swap and disk totals |
| `GET /api/overview?range=1h\|6h\|24h\|7d` | cpu, ram and swap series, latest values, load |
| `GET /api/interfaces` | interfaces with address, state, speed, bytes today |
| `GET /api/network?iface=eth0&range=24h` | speed series in Mbps, current speed, 24 h totals |
| `GET /api/traffic/hourly?iface=eth0` | last 24 hourly buckets in MB |
| `GET /api/processes` | the five busiest processes: pid, name, CPU and memory use |
| `GET /api/stream` | server-sent events, one `sample` event per interval |
| `GET /api/settings` | what the settings page shows; a saved secret is not sent back |
| `PUT /api/settings/alerts` | save the limits, the webhook and the email block |
| `PUT /api/settings/telegram` | save the bot token, the chat id and the interval |
| `PUT /api/settings/view` | save the default interface and the hostname switch |
| `POST /api/settings/telegram/test` | send one report now |
| `PUT /api/settings/password` | change the login password |

A `PUT` or `POST` call needs the header `X-Pulse: 1`.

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
internal/api/            JSON handlers, login, live stream, settings page calls
internal/telegram/       one message to one chat through the bot API
internal/report/         the short text report for Telegram
web/index.html           the panel page
docs/screenshots/        the images in this file
config.example.json      settings
pulse.service            systemd unit
internal/alert/          limit checks, webhook and email output
install.sh               the installer: asks for name, password, port, domain
update.sh                becomes /usr/local/bin/pulse-update
backup.sh, restore.sh    become pulse-backup and pulse-restore
uninstall.sh             becomes pulse-uninstall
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
