# SA30 Remote

[Deutsch](README.de.md) · **English**

Unofficial web remote for the **Arcam SA30** integrated amplifier: volume, inputs, Dirac, DAC filter, web radio and more, in the browser on phone, tablet and desktop. One small program on your home network. No cloud and no account.

> **Unofficial project.** Not affiliated with Arcam, Harman or Dirac. **Use at your own risk**, see [Disclaimer](#disclaimer).

<p align="center">
  <img src="docs/screenshots/desktop.png" alt="SA30 Remote on the desktop" width="100%">
</p>
<p align="center">
  <img src="docs/screenshots/handy.png" alt="Volume on a phone" width="24%">
  <img src="docs/screenshots/handy-radio.png" alt="Web radio on a phone" width="24%">
  <img src="docs/screenshots/handy-einstellungen.png" alt="Settings on a phone" width="24%">
  <img src="docs/screenshots/handy-hinweis.png" alt="Notice on first start" width="24%">
</p>
<p align="center">
  <img src="docs/screenshots/handy-musik.png" alt="Music library on a phone" width="24%">
  <img src="docs/screenshots/handy-album.png" alt="Album and mini player on a phone" width="24%">
</p>

## Features

- Volume dial with safety design: drag the handle only, no mouse wheel or keyboard (see [Volume safety](#volume-safety)), mute, power on/off
- Select inputs, and hide or rename them (saved per browser)
- "Now playing" with play/pause/next on NET/USB
- Web radio via UPnP: station search (radio-browser.info, popular stations in your country), up to 6 favourites per device
- Your own music library from **Jellyfin**, **Navidrome/Subsonic** or a **UPnP/DLNA media server** (MinimServer, NAS …), set up in the app: browse albums, artists and playlists, search, queue, gapless playback where the SA30 supports it. The SA30 fetches the files itself (see [Your own music](#your-own-music-jellyfin-navidrome-upnpdlna))
- Balance, Dirac room correction, DAC filter, Analogue Direct
- Settings: display, phono MM/MC, auto standby, maximum volume, device info, diagnostics
- English and German: follows the browser language, can be changed under Settings → Language
- Can be added to the home screen as an app (iOS/Android)
- Shows when the amplifier is unreachable, and lets it go into standby when nobody has the app open

Tested with an SA30 running firmware 1.72. Other Arcam devices with a similar protocol may partly work but are untested.

## First start

A short assistant guides you through it on every new phone or browser: **1** notice and disclaimer, **2** connect the amplifier (searched on your network, or enter its IP), **3** optional: pick up to 6 web radio stations, **4** optional: connect your Jellyfin server. You can run it again under Settings → Setup. No configuration file is needed.

## App or server?

SA30 Remote comes in two forms. Both share the same core and the same interface.

| | App (Mac) | Server (Linux, Docker) |
|---|---|---|
| What it is | an app on one device | a small program on a computer on your home network |
| Who controls the SA30 | this device itself | any phone, tablet or computer on your home network, in the browser |
| Installation on phones/tablets | none (iPhone/iPad app in the works) | none: open `http://<computer-ip>:8030` or scan the QR code shown at start |
| Runs while | the app is open | the computer is on (as a system service or container: around the clock) |
| Music playback | the SA30 plays a playlist itself, so the music can keep playing while the Mac sleeps | the server keeps the queue and hands the SA30 one track after another |

Rule of thumb: for your own desk, the Mac app is enough. If the whole family should use it from their phones, run the server on an always-on computer (Raspberry Pi, NAS, home server).

The Mac app is attached to each [release](https://github.com/chpusch/sa30-remote/releases) as `SA30Remote-mac.zip`. The single executable for macOS (below) is the server version and is started in the terminal.

## Two ways to run the server

| | Single executable (no Docker) | Docker Compose |
|---|---|---|
| Requirements | nothing (one file, about 7 MB) | Docker + Git |
| Setup | download or build the file, then run it | clone the repo, build the container (image about 11 MB) |
| Always on | as a system service (see below) | automatic (`restart: unless-stopped`) |
| Runs on | Linux, Raspberry Pi (ARMv6 and newer), Mac (Intel/Apple), NAS | home server with Docker/Portainer, Traefik |

SA30 Remote is written in **Go** and has no third-party dependencies. The web interface is built into the executable. The computer must be on the **same home network** as the SA30.

## Single executable (no Docker)

**Download:** ready-made executables are available under [Releases](https://github.com/chpusch/sa30-remote/releases), with checksums in `SHA256SUMS.txt`.

Or build them yourself. This needs [Go](https://go.dev/dl/) 1.23 or newer, for building only:

```bash
git clone https://github.com/chpusch/sa30-remote.git
cd sa30-remote
./build.sh            # output in dist/, e.g. sa30remote-linux-arm64 for a Raspberry Pi
```

| File | System |
|---|---|
| `sa30remote-linux-amd64` | Linux PC/server, many NAS (Intel/AMD) |
| `sa30remote-linux-arm64` | Raspberry Pi 3/4/5 with a 64-bit OS, ARM NAS |
| `sa30remote-linux-armv7` / `-armv6` | older Raspberry Pi / 32-bit OS |
| `sa30remote-darwin-arm64` / `-amd64` | Mac with Apple silicon / Intel |

Run it: on macOS simply double-click the file, or in a terminal:

```bash
./sa30remote-linux-arm64 --host 192.168.1.50      # IP of the SA30; without --host, search for it in the app
```

**What you see:** a console/terminal window opens and stays open while SA30 Remote is running. It shows:
- the address on this computer (`http://localhost:8030`) and on your phone or tablet (e.g. `http://192.168.1.20:8030`),
- a **QR code**: scan it with your phone camera and the app opens on the phone,
- notes on the firewall and the password (see [Security](#security)).

The app also **opens in your default browser automatically**. There is no icon in the menu bar or taskbar: **closing the window stops SA30 Remote.** If you start it a second time, it just opens the browser again. The selected amplifier IP is saved in `~/.sa30remote.json`.

**Firewall prompt on first start:** macOS (if its firewall is on) asks whether SA30 Remote may accept incoming connections. Allow it **for private networks only**. Without this, the app works on this computer but not on your phone.

**Options:**
- `--host` (IP of the SA30), `--port` (default 8030), `--version`
- `--local`: reachable on this computer only, not from your phone (same as `SA30_LOCAL=1`)
- `--no-browser`: do not open the browser on start

All environment variables from the table below work the same way, for example:

```bash
SA30_PASSWORD=secret ./sa30remote-linux-arm64
```

**Mac:** macOS blocks a file downloaded from the internet on first start ("unidentified developer"). Allow it with `xattr -d com.apple.quarantine sa30remote-darwin-arm64` or via right-click → Open. Files you built yourself are not affected.

**Windows:** there is no ready-made file (untested). You can build it yourself with `GOOS=windows go build .`, without any guarantee.

### Running in the background (Linux / Raspberry Pi with systemd)

Without a system service the server stops when you close the terminal. With this service it keeps running and starts again after a reboot:

```bash
sudo install -m 755 dist/sa30remote-linux-arm64 /usr/local/bin/sa30remote

sudo tee /etc/systemd/system/sa30remote.service >/dev/null <<'UNIT'
[Unit]
Description=SA30 Remote
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/sa30remote
Environment=SA30_HOST=192.168.1.50
Environment=SA30_CONFIG=/var/lib/sa30remote/sa30remote.json
DynamicUser=yes
StateDirectory=sa30remote
Restart=always

[Install]
WantedBy=multi-user.target
UNIT

sudo systemctl daemon-reload
sudo systemctl enable --now sa30remote
```

Status and log: `systemctl status sa30remote` or `journalctl -u sa30remote -f`.

### Updates (no Docker)

Download or build the new executable, replace the old one and restart, e.g. `sudo systemctl restart sa30remote`. Open browsers then load the new version automatically.

## Installing with Docker Compose (at home)

**Requirements:** a Linux computer on the **same home network** as the SA30 (home server, NAS, Raspberry Pi) with Docker and Git.
A cloud server cannot reach the amplifier. Docker Desktop on Mac/Windows does not work either, because it has no real host network.

```bash
git clone https://github.com/chpusch/sa30-remote.git
cd sa30-remote
cp .env.example .env      # optional, only if you want to change something
docker compose up -d --build
```

Then open **`http://<computer-ip>:8030`** in the browser. On a phone, use "Add to Home Screen" to keep it as an app.

### Settings (`.env`)

**Nothing is required.** Without a `.env` file SA30 Remote runs with sensible defaults: the setup assistant finds your amplifier, and you set up your music server in the app. You only need the file if you want to change something.

**Commonly used**

| Variable | What for | Default |
|---|---|---|
| `SA30_PASSWORD` | Password protection (browser login). **Recommended** if the page can be reached from outside your home network. | off |
| `SA30_USER` | User name for it | `sa30` |
| `SA30_HOST` | IP of the amplifier, instead of searching for it in the app | chosen in the app |
| `SA30_PORT` | Port of the web interface | `8030` |

**Rarely needed**

| Variable | What for | Default |
|---|---|---|
| `SA30_SCAN_SUBNETS` | Other networks for the device search, e.g. `192.168.1.0/24` | own network |
| `SA30_IDLE_DISCONNECT` | Seconds without an open page before the connection to the SA30 is closed (so it can go into standby). `0` = always connected. | `60` |
| `TZ` | Time zone for the diagnostics, e.g. `Europe/London` | server time zone |

**Music via variables instead of the app** (Jellyfin only; values set here lock the setup in the app, see [Your own music](#your-own-music-jellyfin-navidrome-upnpdlna))

| Variable | What for | Default |
|---|---|---|
| `SA30_JELLYFIN_URL` | Address of your Jellyfin server, e.g. `https://jellyfin.example.com` | – |
| `SA30_JELLYFIN_KEY` | API key (Jellyfin: Dashboard → API Keys). **Required if `SA30_JELLYFIN_URL` is set.** | – |
| `SA30_JELLYFIN_USER` | User whose library is shown | first administrator |
| `SA30_JELLYFIN_STREAM_URL` | A different address at which the **SA30** reaches Jellyfin, e.g. `http://192.168.1.10:8096` | same as `SA30_JELLYFIN_URL` |
| `SA30_MUSIC_DIRECT` | Formats the SA30 gets unchanged (applies to every music server) | `flac,mp3,aac,alac,wav,aiff,ogg,opus` |
| `SA30_MUSIC_MAX_RATE` | Highest sample rate the SA30 gets unchanged | `384000` |

Variables only for running behind Traefik are listed [there](#with-traefik-own-domain-https). After changing `.env`: `docker compose up -d`.

### Updates

```bash
./update.sh     # = git pull + docker compose up -d --build
```

Open browsers and home-screen apps then load the new version automatically. The version number is shown at the bottom of the page and under Settings → Device.

### Useful commands

```bash
docker compose ps          # status (incl. "healthy")
docker compose logs -f     # log
docker compose down        # stop (saved settings stay in the volume)
```

### With Traefik (own domain, HTTPS)

`docker-compose.traefik.yaml` attaches SA30 Remote directly to your Traefik's Docker network, like any other container. There is no extra proxy and no host network.

1. The Docker network must exist and Traefik must be attached to it (e.g. `docker network create traefik_sa30`).
2. Add to `.env` (or in Portainer under "Environment variables"):

   | Variable | Required? | What for | Default |
   |---|---|---|---|
   | `COMPOSE_FILE` | **yes** | `docker-compose.traefik.yaml`, so this file is used instead of the normal one | – |
   | `SA30_DOMAIN` | **yes** | Domain at which SA30 Remote should be reachable, e.g. `sa30.example.com` | – |
   | `SA30_PASSWORD` | recommended | Password protection once the domain is reachable from outside | off |
   | `TRAEFIK_NETWORK` | only if different | Docker network Traefik is attached to | `traefik_sa30` |
   | `TRAEFIK_ENTRYPOINT` | only if different | Name of your HTTPS entrypoint in Traefik | `websecure` |
   | `TRAEFIK_CERTRESOLVER` | only if different | Name of your certificate resolver in Traefik | `letsencrypt` |
   | `SA30_BIND` | no | `0.0.0.0` = also reachable directly on the LAN at `http://<server-ip>:8030` | `127.0.0.1` (Traefik only) |
   | `SA30_DNS` | no | DNS server on your home network, if the container cannot resolve names (see below) | Docker default |
   | `SA30_HOST` | no | IP of the amplifier, instead of searching for it in the app | chosen in the app |

   Smallest example:
   ```env
   COMPOSE_FILE=docker-compose.traefik.yaml
   SA30_DOMAIN=sa30.example.com
   SA30_PASSWORD=...
   ```
3. `docker compose up -d --build`. Thanks to `COMPOSE_FILE`, `./update.sh` works unchanged.

The interface is then reachable **only via the domain** (HTTPS). By default port 8030 is open only locally on the server (`127.0.0.1`, e.g. for `curl localhost:8030/healthz`).
With `SA30_BIND=0.0.0.0` it is also reachable directly on your home network at `http://<server-ip>:8030`.
In this bridge network the search for UPnP/DLNA media servers often finds nothing (many servers reply from a port Docker's NAT drops). Then enter the server's address by hand: IP and port (e.g. `192.168.1.5:9365`) or the address of its device description. The iOS/Mac app or SA30 Remote on a PC finds the server and shows that address.

Differences from the host network:
- **Amplifier IP:** on first start the app searches for the amplifier. In the Docker network the container only sees its internal address (172.x), so it also searches the network of the browser that asks (Traefik passes it on). If nothing is found, enter the network (e.g. `192.168.1.x`) or the IP of the SA30 in the dialog; the choice is saved. Alternatively set `SA30_HOST`.
- If the container cannot resolve names from your home network (error `no such host`, e.g. for the Jellyfin domain), set `SA30_DNS` to your local DNS server (router, Pi-hole), e.g. `SA30_DNS=192.168.1.1`. One IP only. Empty = Docker default.
- After that, the device search scans the /24 network of the amplifier. For other networks, set `SA30_SCAN_SUBNETS=192.168.1.0/24`.
- The UPnP search for web radio goes directly to the amplifier's IP. This worked in testing. If radio does not start on a real SA30, check Settings → Diagnostics, section "UPnP". Otherwise use the normal `docker-compose.yaml` (host network).
- Tested with **Traefik 3.6**. Older versions such as 3.4 cannot talk to **Docker 29** ("client version 1.24 is too old").

### Why `network_mode: host`?

The container has to behave like a normal device on your home network:
- control of the SA30 via TCP port 50000,
- device search in the local /24 network,
- UPnP/SSDP multicast for web radio.

This does not work reliably in a normal Docker bridge network. That is why there is no `ports:` mapping: the container listens directly on the computer's `SA30_PORT`.

### Optional: Coolify

If you run Coolify on your home network: Application → GitHub repo → build pack **Docker Compose**. Enter the variables from the table above under "Environment Variables".
Because of the host network, Coolify does not assign a domain automatically. The interface is reachable at `http://<server-ip>:8030`.

## Development & testing without an amplifier

```bash
python3 tools/sim/fake_amp.py &      # amplifier simulator (TCP 127.0.0.1:50000)
python3 tools/sim/fake_upnp.py &     # UPnP renderer simulator for web radio and music
python3 tools/sim/fake_jellyfin.py & # Jellyfin simulator (optional; user musik / test)
(cd tools/sim && python3 fake_subsonic.py &)   # Navidrome simulator (optional; API key testapikey)
(cd tools/sim && python3 fake_dlna.py &)       # UPnP/DLNA server simulator (optional; address 127.0.0.2)
go run . --host 127.0.0.1
# with the music library: SA30_JELLYFIN_URL=http://127.0.0.1:8096 SA30_JELLYFIN_KEY=testkey go run . --host 127.0.0.1
go test ./...                        # protocol tests with real answers from an SA30
```

Then open http://localhost:8030.

The amplifier simulator mimics a real SA30 (firmware 1.72). It can replay different Dirac behaviours with `FAKE_EQ=table`, `example` or `rc5` (default: `table`).

Code layout (the core lives in the package `core/`, shared by the program and the iOS app):
- `main.go`, `start.go`, `qr.go`: program start, console output, QR code
- `core/app.go`: entry point of the core (`core.New`, `Start`, `Handler`)
- `core/protocol.go`: frames, tables
- `core/amp.go`: connection, queue, state, commands
- `core/radio.go`: UPnP web radio
- `core/music.go`, `core/music_setup.go`, `core/music_jellyfin.go`, `core/music_subsonic.go`, `core/music_dlna.go`, `core/player.go`: music library (source interface, setup, Jellyfin, Subsonic, UPnP/DLNA, queue and UPnP playback)
- `core/discovery.go`: device search
- `core/server.go`: HTTP, live updates
- `core/web/`: the interface, embedded into the executable; translations are in `core/web/index.html` (`const L`)

Code comments and the changelog are in German.

## Python version (backup)

Up to version 1.8.1, SA30 Remote was a Python program. It is kept unchanged in `python/` and can still be used if needed. It is no longer maintained, is German only and does not show the notice on first start:

```bash
python3 python/sa30remote.py --host 192.168.1.50      # Python 3.8+, no dependencies
```

With Docker: replace `build: .` with `build: ./python` in the compose file.

## SA30 standby

Constant queries keep the SA30 awake, so it never goes into standby. SA30 Remote therefore only talks to the amplifier while someone has the page open:
- When no page is open any more, the connection is closed after about a minute (`SA30_IDLE_DISCONNECT`). The SA30 is then left completely alone.
- When the page is in the background (other tab, phone locked), it disconnects after 30 seconds and reconnects as soon as you come back.
- Commands from scripts (e.g. Home Assistant via `curl`) open the connection briefly when needed.

If another controller with a permanent connection runs at the same time (e.g. the Arcam integration of Home Assistant), it will still keep the SA30 awake.

## Where does the radio stream come from?

The SA30 fetches every station **directly from the broadcaster**, including https URLs. Neither the phone nor the server streams anything. Confirmed on an SA30 with firmware 1.72.
Settings → Diagnostics shows the last stream URL handed to the SA30 ("Radio stream").

## Your own music (Jellyfin, Navidrome, UPnP/DLNA)

The card **Music** and a full-screen **library** show your own music: albums, artists, playlists, search, queue (play next, add to queue, repeat, shuffle) and a mini player. The SA30 Remote server reads the library and controls playback; the **SA30 fetches each track directly from the music server** via UPnP, like web radio. Neither the phone nor the SA30 Remote server streams audio.

Supported:

| Server | Sign-in | Notes |
|---|---|---|
| **Jellyfin** (10.9 or later) | user name and password (only a token is stored) or API key | recently added, favourites, discover |
| **Navidrome** and other **Subsonic** servers (gonic, Airsonic, Ampache, LMS …) | **API key** (Navidrome 0.65 or later: Players → open a player → "Generate API key") or user name and password | With Navidrome, the server decides per track whether the SA30 can play it directly or which format to convert to (OpenSubsonic "transcoding"). |
| **UPnP/DLNA media servers** (MinimServer, Asset UPnP, Synology/QNAP media server, Twonky, Serviio …) | none | Browse the server's folders. The tabs Albums, Artists and Playlists appear when the server has such folders; search when the server supports it. |

### Setting it up in the app

On the start page, tap **Set up music server** (or Settings → Setup → Music server):

1. **Server address** (Jellyfin, Navidrome & co.): the address you open the server with in the browser (`https://music.example.com`, `192.168.1.10:4533`; a copied `…/web/#/home` is fine). **Check** recognises the server type and shows name and version.
   **UPnP/DLNA:** **Search home network** lists the media servers found, or enter the server's IP address (or the address of its device description).
2. **Sign in** (not for UPnP/DLNA). The app offers what the server supports and preselects the better option. Jellyfin: user name and password; the password is not stored, only an access token for this user (tip: a dedicated user without administrator rights). Navidrome: API key. Without an API key, a Subsonic server needs a token derived from the password, which SA30 Remote has to store and which works like a password.
3. **Address for the SA30:** usually "Same as above". If the SA30 cannot reach that address (domain that only resolves outside your home network, self-signed certificate, a server in Docker reporting an internal address), choose "Other address" and enter the local one. Jellyfin's own suggestion is offered when it differs.
4. **Connect and save.**

If the address cannot be found (error "not found (DNS)") and SA30 Remote runs in Docker with the Traefik variant, the container does not know the domain from your home network: set `SA30_DNS` in `.env` to your local DNS server (router, Pi-hole) and restart the container, or use the IP address of the server. The app shows this hint itself. In the Traefik variant (Docker network), searching for UPnP servers works by asking every address of the amplifier's and the browser's network directly; if a server is not found, enter its IP address.

**Where is it stored?** In the settings file of SA30 Remote (Docker: volume `/data/sa30remote.json`), readable only by the program's user. Stored are the address, the address for the SA30, the user name and the access token or API key, never the password. They are never sent to the browser and are hidden in the diagnostics. If the server address is changed, you have to sign in again. **Disconnect** deletes the sign-in (and signs a Jellyfin token out). API keys are revoked in the music server itself. Anyone on your home network who can open SA30 Remote can change this setting (as with the amplifier IP); protect the whole app with `SA30_PASSWORD` if needed.

### Alternatively: environment variables (Jellyfin only)

`SA30_JELLYFIN_URL`, `SA30_JELLYFIN_KEY` (API key), optionally `SA30_JELLYFIN_USER` and `SA30_JELLYFIN_STREAM_URL`, see [Settings](#settings-env). If they are set, they take precedence and the setting is locked in the app.

### How it works

Tested with a real SA30 (firmware 1.72) and Jellyfin over https: library, playback and queue work. Navidrome/Subsonic and UPnP/DLNA were tested with simulators of the servers, not yet with a real SA30.

Formats: FLAC, ALAC, WAV/AIFF up to 24 bit/384 kHz, MP3, AAC, OGG Vorbis and Opus are passed through unchanged (tested on a SA30). Everything else (e.g. DSD, WMA, above 384 kHz, multichannel, Dolby/DTS) is converted on the fly (multichannel is mixed down to stereo): by Jellyfin and Navidrome to FLAC, by other Subsonic servers to MP3 320 (seeking is not available for converted tracks). UPnP/DLNA servers cannot be asked to convert; SA30 Remote picks the best variant the server offers (e.g. MinimServer's converted resources). Lossless files above 384 kHz or 24 bit, multichannel and Dolby/DTS files that a UPnP/DLNA server offers only in that form are not sent to the SA30. Adjust with `SA30_MUSIC_DIRECT` / `SA30_MUSIC_MAX_RATE`.

The queue lives on the SA30 Remote server, so playback continues when the phone is locked or the page is closed. At the end of each track the server starts the next one; if the SA30 supports it, the next track is handed over in advance (gapless). Playback control is given up as soon as something else plays on the SA30 (web radio, another app), another input is selected or the SA30 goes into standby.

The stream address handed to the SA30 contains the token (the SA30 cannot send headers). It only goes to the SA30 on your home network.

Other music servers (Subsonic/Navidrome, Emby, Plex …) can be added through the same interface, see [docs/music-sources.md](docs/music-sources.md).

## Volume safety

A volume that jumps up by accident can damage speakers, headphones and hearing. That is why the volume in SA30 Remote can only be changed deliberately:

- **Drag the handle only.** You change the volume by grabbing the handle (the dot at the end of the gold arc, i.e. at the current volume) and turning it around the dial.
- **Tapping the scale does nothing.** A tap or click on the dial is not meant to jump to that position, not even next to the handle.
- **Relative and limited.** The volume follows only the distance you actually turn. At 0 and at the maximum the dial stops. Turning further does not wrap around from quiet to loud.
- **Dead zone.** Nothing happens during the first few degrees. A finger that only brushes or swipes across the handle (e.g. while scrolling the page on a phone) does not change the volume.
- **No mouse wheel, no keyboard.** Scrolling with the mouse or trackpad over the dial, arrow keys and keyboard shortcuts (including mute) do not change the volume. A trackpad swipe sends dozens of steps at once, and arrow keys are often used for scrolling.
- **Buttons − and +** change the volume by exactly one step per tap.
- **The amplifier's limits apply.** The dial ends at the SA30's maximum volume, and on NET/USB at its maximum streaming volume. Both can be set under Settings. Raising them removes this protection, so please keep them at a sensible level.

These measures are meant to prevent accidental changes. Errors in the software, the network or the amplifier still cannot be ruled out entirely; no warranty or liability is accepted (see [Disclaimer](#disclaimer)).

## Security

- **Home network only:** SA30 Remote is meant for your home network. It listens on port 8030 so that phones and tablets on your Wi-Fi can reach it, but it **does not open any port on your router**, so it is not reachable from the internet (unless you set that up yourself, e.g. with Traefik as described above).
  If the firewall asks on first start, allow **private networks only**. Do not leave it running on a laptop in public Wi-Fi (hotel, café), or start it with `--local` there: then it is only reachable on the computer itself.
- **Password:** Without `SA30_PASSWORD`, anyone on your home network who opens the page can control the amplifier (always only up to its maximum volume). At home that is usually what you want, so the whole family can use it. If the interface is reachable from outside (e.g. via a domain), always set a password.
- **Protection against other websites:** Commands are only accepted when they come from the SA30 Remote page itself. A malicious website therefore cannot, for example, turn up the volume in the background.
  Your own scripts (e.g. Home Assistant) still work, as long as they send commands as JSON:
  `curl -X POST http://<server>:8030/api/cmd -H 'Content-Type: application/json' -d '{"action":"mute","value":"toggle"}'`
- **Encryption:** The built-in web server only speaks HTTP. For access from outside, put a reverse proxy with HTTPS in front of it (e.g. Traefik, see above).
- **No third-party packages:** The app only uses the Go standard library. The Docker image contains just the executable and certificates. Inside the container it runs as a normal user, not as root.

## Disclaimer

SA30 Remote is an unofficial, private project with public source code. It is not developed, supported or reviewed by Arcam, Harman or Dirac. All trademarks and product names belong to their respective owners.

- **Use at your own risk.** The app controls the amplifier through its network control interface. Software or operating errors, network problems or unexpected behaviour of the device cannot be ruled out. To protect speakers and hearing, care has been taken that the volume can only be changed deliberately (see [Volume safety](#volume-safety)). Errors still cannot be ruled out entirely; no warranty or liability is accepted for this.
- **No firmware changes.** Only the control interface documented by the manufacturer is used, plus the UPnP standard for web radio.
- **No warranty, no liability.** The software is provided free of charge and "as is". To the extent permitted by law, the contributors accept no liability for damage of any kind, in particular to amplifiers, speakers, headphones or other equipment, for hearing damage, data loss or consequential damage. Liability that cannot be excluded by law, in particular for intent and gross negligence and for injury to life, body or health, remains unaffected.
- **Third parties.** The station search uses [radio-browser.info](https://www.radio-browser.info). The streams come from the respective broadcasters. No responsibility is taken for their content or availability.
- **Privacy.** The app sends no data to the contributors. Favourite stations and display settings are stored only in the respective browser. The server stores only the amplifier's IP.

On first opening, the app shows this notice on every device. It only connects to the amplifier after you confirm it.

## About

I love the sound and the power of my SA30. For controlling it, though, I wanted an app that fits me exactly. So I built a simple, fast remote with the essentials: start the radio without detours and play music from your own library, in a lean, intuitive interface. It is part of [vibedadventures](https://vibedadventures.de): small apps that solve a real problem, built to find out how far you can get with AI in design and development.

If SA30 Remote makes life with your SA30 a little nicer, you can [buy me a coffee](https://buymeacoffee.com/chpusch). Thank you!

## License

[PolyForm Noncommercial License 1.0.0](LICENSE): free to use, change and share for private and other non-commercial purposes, without any warranty or liability. Commercial use (e.g. in a paid product or service, or by a company) needs a separate license; ask via [vibedadventures.de](https://vibedadventures.de). Contributions: see [CONTRIBUTING](CONTRIBUTING.md).

Because of the non-commercial restriction, SA30 Remote is "source available" rather than open source in the strict (OSI) sense. The executables contain the Go standard library ([license](THIRD_PARTY_LICENSES.md)). Changes per version: [CHANGELOG](CHANGELOG.md) (German).

## Troubleshooting

- **"pull access denied for sa30remote" (Portainer):** The image is built locally and is not on any registry. The compose files set `pull_policy: build` for this, so use the current version. In Portainer, create the stack as a **repository stack**. Do not paste it into the web editor, because then the source code needed for building is missing.
- **"cannot share the host's network namespace when user namespaces are enabled":** Docker runs with user namespaces (`userns-remap`, e.g. on some NAS or Portainer setups). `docker-compose.yaml` (host network) sets `userns_mode: host` for this, so use the current version (`git pull`). The Traefik variant uses a normal Docker network and works with user namespaces as they are. The program still switches to a normal user (UID 1000) right after start.
- **Device not found:** Network standby must be enabled on the SA30. Otherwise enter the IP manually.
- **"Amplifier unreachable":** The SA30 has not answered for 15 seconds (e.g. switched off at the mains, or network standby off). The app keeps retrying and is back as soon as the amplifier answers.
- **Music: "… was not found (DNS)" / "no such host":** the container cannot resolve the music server's domain. Set `SA30_DNS` (Traefik variant) or use the IP of the Jellyfin server as address.
- **Music: library appears, but nothing plays:** the SA30 cannot reach the stream address (domain only resolvable elsewhere, self-signed certificate). Set Settings → Music server → Address for the SA30 to `http://<jellyfin-ip>:8096` (or `SA30_JELLYFIN_STREAM_URL`). Settings → Diagnostics, section "Music server", shows the address handed to the SA30 (key hidden) and the last error.
- **Music: albums with 0 tracks:** use version 2.6.2 or newer. The diagnostics line "Albumtitel" (section "Music server") shows which query returned tracks.
- **Values are wrong:** Settings → Create diagnostics, then copy the text. It shows the amplifier's raw answers.
- **Health check:** `GET /healthz` returns `{"ok": true, "connected": …}`.
