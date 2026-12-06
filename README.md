<div align="center">

<pre>
██╗  ██╗██╗     ██╗   ██╗██████╗  ██████╗
██║ ██╔╝██║     ╚██╗ ██╔╝██╔══██╗██╔═══██╗
█████╔╝ ██║      ╚████╔╝ ██████╔╝██║   ██║
██╔═██╗ ██║       ╚██╔╝  ██╔══██╗██║   ██║
██║  ██╗███████╗   ██║   ██║  ██║╚██████╔╝
╚═╝  ╚═╝╚══════╝   ╚═╝   ╚═╝  ╚═╝ ╚═════╝
</pre>

**Short links. Zero friction.**

A self-hosted URL shortener that runs on your own machine:
one Go binary, no database server, no Docker, zero external dependencies.

</div>

---

## Table of contents

- [What is Klyro?](#what-is-klyro)
- [Why Klyro?](#why-klyro)
- [Features](#features)
- [Installation](#installation)
  - [Windows](#windows)
  - [Linux](#linux)
- [System architecture](#system-architecture)
- [API](#api)
- [Configuration](#configuration)
- [Project layout](#project-layout)
- [Design decisions](#design-decisions)
- [Limitations](#limitations)
- [References](#references)

---

## What is Klyro?

Klyro turns long, unwieldy URLs like

```
https://docs.google.com/spreadsheets/d/1aB2cD3eF4gH5iJ6kL7mN8oP9qR0sT/edit#gid=123456789
```

into short, memorable ones like

```
http://localhost:8080/q4-report
```

and counts every click. It ships with a terminal-style web UI and a JSON REST API, and stores everything in a
single JSON file inside the repo. Clone it, run it, and it works. Nothing else needs to be installed besides Go.

## Why Klyro?

Long links are everywhere: shared drive folders, dashboards, tracking-laden marketing URLs, internal tools with
query strings a mile long. They break in chat messages, look terrible on slides, are impossible to read aloud,
and nobody can type them from a printed poster.

Public shorteners solve that, but at a cost:

| Problem with hosted shorteners                                   | How Klyro handles it                                               |
|------------------------------------------------------------------|--------------------------------------------------------------------|
| **Your links and click data live on someone else's servers**     | Everything stays in `data/links.json` on *your* machine            |
| **Free tiers cap links, hide analytics, or expire custom aliases** | Unlimited links, aliases and click counts, free forever            |
| **Third-party tracking and interstitial ads** on your visitors    | Plain 302 redirect, no tracking scripts, no ads                    |
| **Internal URLs leak** when shortened by a public service        | Run it on your LAN; internal links never leave your network        |
| **Vendor lock-in**: if the service dies, every printed link dies  | You own the code and the data; plain JSON is trivial to migrate    |
| **Heavy self-hosted alternatives** need Postgres, Redis, Docker... | One binary. `go run` and you are done                              |

### Where it is useful

- **Teams and classrooms**: share `/standup`, `/handbook` or `/assignment-3` instead of long Drive or Notion links.
- **Events and print**: posters, slides, QR codes and business cards stay short and readable.
- **Campaigns**: create aliases like `/promo-2026`, then see which channel got clicks.
- **Temporary access**: links that expire after 1 hour, 1 day, 7 days or 30 days, handy for time-limited forms or downloads.
- **Homelab and LAN**: memorable shortcuts to router admin pages, NAS dashboards and local services.
- **Automation**: shorten links from scripts or other apps through the REST API.
- **Learning**: a small, readable, fully tested codebase that shows how a real URL shortener works end to end.

## Features

- Random 7-character codes (`/Oy5ASrB`) or **custom aliases** (`/promo-2026`)
- Fast redirects with **click counting**
- Optional **link expiry**; expired links return `410 Gone`
- **Terminal-style web UI** (dark and light mode, mobile friendly) to create, copy, list and delete links
- **JSON REST API**
- **URL validation**: only `http`/`https`, and `https://` is added automatically when missing
- **Crash-safe storage**: atomic writes, so the data file is never left half-written
- **Single binary**: the UI is embedded, so the executable can be copied anywhere

## Installation

Klyro only needs **[Go](https://go.dev/dl/) 1.25 or newer** (and Git to clone the repo). No database, no Docker.

| Step | Windows | Linux |
|------|---------|-------|
| 1. Install Go + Git | `winget install GoLang.Go Git.Git` | official tarball or package manager |
| 2. Get the code | `git clone …` | `git clone …` |
| 3. Run | `run.bat` | `./run.sh` |
| 4. Open | http://localhost:8080 | http://localhost:8080 |

### Windows

**1. Install Go and Git**

Open **PowerShell** or **Command Prompt** and run:

```powershell
winget install --id GoLang.Go -e
winget install --id Git.Git -e
```

No `winget`? Download the installers instead: [Go `.msi`](https://go.dev/dl/) and [Git for Windows](https://git-scm.com/download/win).
**Close and reopen the terminal** afterwards so `go` and `git` are on your `PATH`, then check:

```powershell
go version     # should print go1.25 or newer
```

**2. Get the code**

```powershell
git clone https://github.com/diobeethoven/urlshortener.git klyro
cd klyro
```

No Git? On GitHub click **Code → Download ZIP**, extract it, and open a terminal in the extracted folder.

**3. Run Klyro**

Double-click **`run.bat`** in File Explorer, or from the terminal:

```powershell
.\run.bat
```

You should see `msg="klyro is running" addr=:8080`. Open **http://localhost:8080**. Press `Ctrl+C` to stop.

**4. (Optional) Build a standalone `.exe`**

```powershell
go build -o bin\klyro.exe .\cmd\server
.\bin\klyro.exe
```

`klyro.exe` contains the whole app (UI included). Copy it anywhere; it creates `data\links.json` next to
where you run it.

**5. (Optional) Start Klyro automatically when you log in**

1. Build `klyro.exe` (step 4).
2. Press `Win + R`, type `shell:startup`, press Enter.
3. In that folder, right-click → **New → Shortcut**, and point it to `bin\klyro.exe`.
4. Open the shortcut's **Properties** and set **Start in** to the Klyro folder, so `data\links.json` is always the same file.

> **Using it from other devices on your network?** The first time Klyro starts, Windows Defender Firewall asks
> whether to allow access. Choose **Private networks**. Then start it with your LAN IP as base URL, e.g.
> `.\run.bat -base-url http://192.168.1.10:8080` (find your IP with `ipconfig`).

### Linux

**1. Install Go and Git**

Distribution packages are often older than Go 1.25, so the **official tarball** is the most reliable option
(use `arm64` instead of `amd64` on ARM machines such as a Raspberry Pi):

```bash
# Git
sudo apt install -y git        # Debian / Ubuntu
# sudo dnf install -y git      # Fedora / RHEL
# sudo pacman -S git           # Arch

# Go (official build)
curl -LO https://go.dev/dl/go1.25.7.linux-amd64.tar.gz
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf go1.25.7.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
source ~/.bashrc

go version     # should print go1.25 or newer
```

Alternatives: `sudo snap install go --classic` (Ubuntu), `sudo pacman -S go` (Arch, usually up to date).

**2. Get the code**

```bash
git clone https://github.com/diobeethoven/urlshortener.git klyro
cd klyro
```

**3. Run Klyro**

```bash
chmod +x run.sh
./run.sh
```

(or simply `go run ./cmd/server`). Open **http://localhost:8080**. Press `Ctrl+C` to stop.

**4. (Optional) Build a standalone binary**

```bash
go build -o bin/klyro ./cmd/server
./bin/klyro
```

**5. (Optional) Run as a background service with systemd**

Install the binary and create a service so Klyro starts on boot and restarts if it crashes:

```bash
sudo install -m 755 bin/klyro /usr/local/bin/klyro
sudo useradd --system --no-create-home --shell /usr/sbin/nologin klyro
sudo mkdir -p /var/lib/klyro && sudo chown klyro:klyro /var/lib/klyro

sudo tee /etc/systemd/system/klyro.service > /dev/null <<'EOF'
[Unit]
Description=Klyro URL shortener
After=network.target

[Service]
User=klyro
Group=klyro
Environment=ADDR=:8080
Environment=DB_PATH=/var/lib/klyro/links.json
# Environment=BASE_URL=http://192.168.1.10:8080
ExecStart=/usr/local/bin/klyro
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now klyro
systemctl status klyro          # check it is running
journalctl -u klyro -f          # follow the logs
```

> **Firewall:** to reach Klyro from other devices, open the port, e.g. `sudo ufw allow 8080/tcp` (Ubuntu)
> or `sudo firewall-cmd --add-port=8080/tcp --permanent && sudo firewall-cmd --reload` (Fedora/RHEL).

### macOS

`brew install go git`, then follow the Linux steps 2–4.

### Updating

```bash
git pull
# then restart Klyro (or rebuild the binary / `sudo systemctl restart klyro`)
```

Your links in `data/links.json` are git-ignored, so updates never touch them.

### Running the tests

```bash
go test ./...
```

### Troubleshooting

| Problem | Fix |
|---------|-----|
| `'go' is not recognized` / `go: command not found` | Reopen the terminal after installing Go; on Linux make sure `/usr/local/go/bin` is on `PATH`. |
| `go: go.mod requires go >= 1.25` | Your Go is too old. Install the latest from [go.dev/dl](https://go.dev/dl/). |
| `bind: address already in use` / `Only one usage of each socket address` | Port 8080 is taken. Use another: `run.bat -addr :3000` or `./run.sh -addr :3000`. |
| Short links show `localhost` on other devices | Set `-base-url` (or `BASE_URL`) to your LAN IP or domain. |
| Other devices can't connect | Allow the port in the firewall (see the notes above). |

## System architecture

![Klyro system architecture](docs/architecture.svg)

Klyro is a **single Go process**. All the components below run inside the same binary:

| Component          | Responsibility                                                                    | Code                                                         |
|--------------------|-----------------------------------------------------------------------------------|--------------------------------------------------------------|
| **HTTP server**    | Listens on `ADDR`, routes requests with Go's `ServeMux`, logs each request        | [cmd/server/main.go](cmd/server/main.go)                     |
| **Web UI**         | Static HTML/CSS/JS compiled into the binary with `embed.FS`                       | [web/](web/)                                                 |
| **REST API**       | Create, list, get and delete links as JSON                                        | [internal/shortener/handler.go](internal/shortener/handler.go) |
| **Redirect**       | Looks up `/{code}`, checks expiry, counts the click, responds `302 Found`         | [internal/shortener/handler.go](internal/shortener/handler.go) |
| **Shortener core** | URL normalisation, alias rules, random base62 codes from `crypto/rand`            | [internal/shortener/code.go](internal/shortener/code.go)     |
| **Store**          | In-memory map guarded by `sync.RWMutex`; persists to JSON on every write          | [internal/store/store.go](internal/store/store.go)           |
| **Disk**           | `data/links.json`, written atomically (`.tmp` file, then rename)                  | created at runtime                                           |

### Request flow: creating a link

```mermaid
sequenceDiagram
    autonumber
    participant C as Client (UI / curl)
    participant H as HTTP handler
    participant S as Shortener core
    participant M as Store (memory)
    participant D as data/links.json

    C->>H: POST /api/links {url, alias?, expires_in_hours?}
    H->>S: normalise URL, validate alias
    alt alias provided
        S->>M: Create(alias)
    else no alias
        S->>S: random base62 code (crypto/rand)
        S->>M: Create(code), retry on collision
    end
    M->>D: write links.json.tmp, then rename
    M-->>H: ok / ErrConflict
    H-->>C: 201 {code, short_url, ...} or 409 / 400
```

### Request flow: following a short link

```mermaid
sequenceDiagram
    autonumber
    participant V as Visitor
    participant H as Redirect handler
    participant M as Store (memory)
    participant D as data/links.json

    V->>H: GET /q4-report
    H->>M: Get("q4-report"), O(1) map lookup
    alt not found
        H-->>V: 404 Not Found
    else expired
        H-->>V: 410 Gone
    else ok
        H->>M: IncrementClicks
        M->>D: persist (atomic)
        H-->>V: 302 Found, Location: original URL
    end
```

### Module dependency graph

```mermaid
flowchart LR
    main["cmd/server<br/>(main)"] --> shortener["internal/shortener<br/>handlers · validation · codes"]
    main --> store["internal/store<br/>memory + JSON"]
    main --> web["web<br/>embed.FS UI"]
    shortener --> store
    store --> disk[("data/links.json")]

    style main fill:#111,stroke:#ff3b3b,color:#ededed
    style shortener fill:#111,stroke:#3a3a3a,color:#ededed
    style store fill:#111,stroke:#3a3a3a,color:#ededed
    style web fill:#111,stroke:#3a3a3a,color:#ededed
    style disk fill:#111,stroke:#ff3b3b,color:#ededed
```

## API

| Method   | Path                | Description                      | Success | Errors          |
|----------|---------------------|----------------------------------|---------|-----------------|
| `POST`   | `/api/links`        | Create a short link              | `201`   | `400`, `409`    |
| `GET`    | `/api/links`        | List the 100 most recent links   | `200`   |                 |
| `GET`    | `/api/links/{code}` | Get one link (including clicks)  | `200`   | `404`           |
| `DELETE` | `/api/links/{code}` | Delete a link                    | `204`   | `404`           |
| `GET`    | `/{code}`           | Redirect to the target URL       | `302`   | `404`, `410`    |
| `GET`    | `/healthz`          | Health check                     | `200`   |                 |

**Create a link:**

```bash
curl -X POST http://localhost:8080/api/links \
  -H "Content-Type: application/json" \
  -d '{"url":"https://github.com","alias":"github","expires_in_hours":24}'
```

```json
{
  "code": "github",
  "url": "https://github.com",
  "clicks": 0,
  "created_at": "2026-12-07T10:00:00Z",
  "expires_at": "2026-12-08T10:00:00Z",
  "short_url": "http://localhost:8080/github"
}
```

| Field              | Type   | Required | Notes                                                  |
|--------------------|--------|----------|--------------------------------------------------------|
| `url`              | string | yes      | `http`/`https`; scheme added if missing; max 2048 chars |
| `alias`            | string | no       | 3-32 chars `[a-zA-Z0-9_-]`; `api`, `static`, `healthz` are reserved |
| `expires_in_hours` | int    | no       | `0` = never (default), max `87600` (10 years)          |

Errors are returned as `{"error": "message"}`.

## Configuration

Every option can be set with a flag or an environment variable:

| Flag        | Env        | Default           | Description                                                  |
|-------------|------------|-------------------|--------------------------------------------------------------|
| `-addr`     | `ADDR`     | `:8080`           | Listen address and port                                      |
| `-db`       | `DB_PATH`  | `data/links.json` | Data file location (created automatically)                   |
| `-base-url` | `BASE_URL` | *(auto)*          | Public base URL for short links, e.g. `https://s.example.com` |

```bash
go run ./cmd/server -addr :3000 -base-url http://192.168.1.10:3000
```

To share links with other devices on your network, use your machine's LAN IP as `BASE_URL`.

## Project layout

```
klyro/
├── cmd/server/            entry point: flags, server, graceful shutdown
├── internal/
│   ├── shortener/         HTTP handlers, validation, code generation (+ tests)
│   └── store/             in-memory store with JSON persistence (+ tests)
├── web/                   UI: index.html, app.js, style.css (embedded)
├── docs/                  architecture diagram
├── data/                  links.json, created at runtime (git-ignored)
├── run.bat                Windows launcher
├── run.sh                 Linux / macOS launcher
└── Makefile               run / test / build shortcuts
```

## Design decisions

| Decision | Why |
|---|---|
| **Go standard library only** | No dependency downloads, fast builds, tiny attack surface. Go 1.22+ `ServeMux` supports method and path-parameter routing, so no router library is needed. |
| **JSON file instead of a database** | Zero setup. Reads are served from memory (O(1) map lookup); the file exists only for persistence and is human-readable and easy to back up. |
| **Atomic writes (`.tmp` + rename)** | A crash mid-write can never corrupt `links.json`; you get either the old file or the new one. |
| **Random base62 codes from `crypto/rand`** | 62⁷ ≈ 3.5 trillion combinations. Codes are unguessable (unlike sequential IDs), so links can't be enumerated. Collisions are retried. |
| **`302 Found` instead of `301 Moved Permanently`** | Browsers cache 301s and skip the server on repeat visits, so clicks would go uncounted and deleted or expired links would keep working. 302 keeps Klyro in control. |
| **`410 Gone` for expired links** | Semantically correct: the resource existed but is intentionally no longer available. |
| **Embedded UI (`embed.FS`)** | The binary is the whole app. Copy one file to deploy it. |
| **Graceful shutdown** | `Ctrl+C`/`SIGTERM` lets in-flight requests finish before exit. |

## Limitations

Klyro is deliberately simple. Know its boundaries:

- **No authentication.** Anyone who can reach the server can create and delete links. Run it on `localhost` or a trusted
  network, or put it behind a reverse proxy with auth before exposing it to the internet.
- **Single instance.** The store lives in one process's memory; don't run multiple copies against the same file.
- **Scale.** Each write rewrites the whole JSON file. That is great up to tens of thousands of links; beyond that,
  swap `internal/store` for SQLite or Postgres. The rest of the app depends only on the store's methods.
- **Analytics** are click counts only (no referrer, geo or time series).

## References

**Go standard library**
- [Routing enhancements for Go 1.22](https://go.dev/blog/routing-enhancements): method and wildcard patterns in `net/http.ServeMux`
- [`net/http`](https://pkg.go.dev/net/http): HTTP server, `http.Redirect`, `Server.Shutdown`
- [`embed`](https://pkg.go.dev/embed): embedding the web UI into the binary
- [`crypto/rand`](https://pkg.go.dev/crypto/rand): cryptographically secure random codes
- [`log/slog`](https://pkg.go.dev/log/slog): structured request logging
- [`os.Rename`](https://pkg.go.dev/os#Rename): atomic file replacement used for crash-safe writes
- [`sync.RWMutex`](https://pkg.go.dev/sync#RWMutex): concurrent reads with exclusive writes

**HTTP semantics**
- [RFC 9110 §15.4.3: 302 Found](https://www.rfc-editor.org/rfc/rfc9110#section-15.4.3)
- [RFC 9110 §15.4.2: 301 Moved Permanently](https://www.rfc-editor.org/rfc/rfc9110#section-15.4.2)
- [RFC 9110 §15.5.11: 410 Gone](https://www.rfc-editor.org/rfc/rfc9110#section-15.5.11)
- [MDN: Redirections in HTTP](https://developer.mozilla.org/en-US/docs/Web/HTTP/Redirections)

**URL shortener design**
- [Base62 encoding](https://en.wikipedia.org/wiki/Base62)
- [URL shortening (Wikipedia)](https://en.wikipedia.org/wiki/URL_shortening): history, use cases and the link-rot problem
- [System Design Primer: Pastebin / Bit.ly](https://github.com/donnemartin/system-design-primer/blob/master/solutions/system_design/pastebin/README.md): how large-scale shorteners differ from this single-node design

**UI**
- Visual style inspired by the terminal aesthetic of [opencode](https://opencode.ai), reworked with a red accent
- Font: [JetBrains Mono](https://www.jetbrains.com/lp/mono/) (falls back to Consolas when offline)
