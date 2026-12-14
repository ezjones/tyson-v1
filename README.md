# tyson-v1 (TYSON//OS)

The original sci-fi **TYSON//OS** edition — a single-binary Go daemon, 3D/HUD web dashboard, terminal UI, CLI, and `herdr` desktop view for running, watching, and managing autonomous coding loops across multiple repositories.

> Looking for the newer edition? See **[tyson-v2](https://github.com/ezjones/tyson-v2)** (**Tyson Factory**), which introduces a tactile hardware-inspired UI, a pure-Go SQLite telemetry & scoring engine (`tyson.db`), smart local/remote quality-gate dispatching (`tyson gate`), and native Go CLI commands for GitHub Project boards and repo config.

https://github.com/user-attachments/assets/0ba2d467-c780-4c41-8b67-ff4f5407f87d

## Screenshots

![TYSON//OS Home](docs/screenshots/home.png)

| Loops | Work Board |
| --- | --- |
| ![Loops](docs/screenshots/loops.png) | ![Work](docs/screenshots/work.png) |

| Builds & Runners | Learning (3D) |
| --- | --- |
| ![Builds](docs/screenshots/builds.png) | ![Learning](docs/screenshots/learning.png) |

| Settings |
| --- |
| ![Settings](docs/screenshots/settings.png) |

## What It Does

When you run autonomous coding agents across several repositories at once, visibility quickly breaks down across terminals, logs, GitHub Project boards, and CI pipelines. **tyson-v1** pulls all of it into one lightweight, local-first control plane:

- **Launches and wraps autonomous coding loops** inside isolated terminal sessions (`hc` or `tmux`) and tracks their lifecycle, logs, transcripts, and outcomes.
- **Monitors every active and recent loop in real time** by inspecting `/proc` process trees, run folders, and agent transcripts — surfacing the current role (`coordinator`, `implementer`, `reviewer`, `gate`, `compare`), active subagents, step history, elapsed time, and spend.
- **Aggregates GitHub Project boards, CI builds, and human-attention queues** into a live Server-Sent Events (SSE) hub (`tyson hub`) that drives the web dashboard, terminal UI (`tyson top`), CLI commands, and `herdr` desktop mod simultaneously.

## Key Features

### TYSON//OS Sci-Fi Web Dashboard

Embedded directly in the Go binary (`//go:embed`) with zero external runtime dependencies — all fonts and Three.js are vendored locally:

- **5 Workspaces with a Built-in Tiling & Floating Window Manager** — Switch between **Home**, **Work**, **Loops** (plus **Log**), **Builds**, and **Learning** via the dock or `Alt+1`–`Alt+5`. Toggle `dwindle`, `master`, and `grid` tiling layouts (`Alt+L`), fullscreen the focused pane (`Alt+F`), drag pane gutters, or switch to free-floating windows. Every selection is deep-linkable via hash routes (`#/home`, `#/work/<board>/<n>`, `#/loops/<id>/step/<n>`, `#/log`, `#/builds/<id>`, `#/learning`).
- **Real-Time 3D WebGL & Canvas Telemetry** — Powered by vendored Three.js:
  - **Fleet Gyroscope** — Rotating 3D wireframe core with one orbital gimbal per running loop (color-coded by active role) and perimeter markers for idle loops.
  - **3D Runner Towers** — Stacked wireframe build towers representing each self-hosted runner, filling dynamically with active CI run progress.
  - **Draggable 3D Learning Charts** — Isometric WebGL bar landscapes comparing daily spend and commit counts across repositories, with raycast hover inspection.
  - **Dot-Matrix Ticker & Voice Spectrum Canvas** — Live animated HUD elements that respect reduced-motion preferences.
- **Step Filmstrip & Transcript Replay** — Every loop displays a step-by-step filmstrip with duration, cost, and outcome markers. Click any step (or press `←` / `→`) to inspect historical step details and transcripts, then jump back to live.
- **Needs-You Queue & GitHub Work Board** — Automatically surfaces loops waiting on human decisions alongside GitHub issues labeled `waiting-on-you` (flagging items older than 5 days). Browse discovered GitHub Project v2 boards, read formatted issue details, and move issue statuses optimistically (`POST /api/board/move`) with conflict checks against live loops.
- **CI Builds & Self-Hosted Runner Switching** — Streams GitHub Actions runs across configured organizations, drills down into individual job steps, and lets you turn self-hosted runners `on`, gracefully `off` (drain), or `cancel-drain` (locally or over SSH).
- **Deep Visual Customization (Settings Modal)** — Saved per browser in `localStorage`:
  - **8 Color Palettes:** `Teal`, `Amber`, `Graphite`, `Arc`, `Blueprint`, `Nebula`, `Void`, `Glass` (while preserving semantic loop/role/build colors).
  - **Typography:** 9 display fonts (`Titillium Web`, `Jura`, `Michroma`, `Oxanium`, `Chakra Petch`, `Tektur`, `Syncopate`, `Rajdhani`, `Iosevka`) and 3 monospace fonts (`JetBrains Mono`, `Iosevka`, `Share Tech Mono`).
  - **HUD Effects & Transitions:** Optional CRT retro overlay (phosphor glow, grain, scanlines, vignette), per-pane scan sweep, dot/scanline background texture, 6 page transitions (`Fade`, `Focus`, `Scan`, `Trace`, `Slide`, `Sweep`), CRT power-on boot animation, and `Calm` / `prefers-reduced-motion` mode.

### Interactive Terminal Dashboard (`tyson top`)

A full-screen [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) TUI connected to the hub over its Unix socket:

| Key / Input | Action |
| --- | --- |
| `j` / `k`, `↑` / `↓`, `g` / `G` | Navigate loops |
| `Enter` | Open loop detail (narrow terminals) |
| `[` / `]` | Step backward / forward through loop steps |
| `l` / `m` | Toggle live log view / group log by project |
| `Tab` / `Shift+Tab`, `R`, `/` | Filter by state, filter by repo, or live text search |
| `a` | Attach directly to the selected loop's terminal (`tyson attach`) |
| `s` | Request a clean stop after the current step (with `y/n` confirmation) |
| `w` | Open the selected loop in the web dashboard |
| `r` | Force refresh from the hub |
| Mouse click / drag | Click a build to open it on GitHub; drag pane dividers to resize (persisted to `top-sizes.json`) |
| `?` / `q` | Toggle help / quit |

### Loop Runner & Wrapper (`start`, `stop`, `attach`, `engine`)

- **Dual Terminal Backends** — Launches loops in `hc` terminals by default, or in isolated `tmux` sessions via `--runner tmux`.
- **Clean Step-Boundary Stops** — `tyson stop <id> --after-step` signals the loop to finish its current step cleanly rather than interrupting mid-edit.
- **Process Wrapper (`tyson engine`)** — Captures structured logs and `<start>.outcome.json` records for each engine run and passes notes (`--note` / `--note-file`) and environment overrides (`--knob K=V`).

### Security & Networking

- **Never binds wildcard `0.0.0.0`** — `tyson hub` listens only on a `0600` Unix socket (`$XDG_RUNTIME_DIR/tyson-loop/hub.sock`), `127.0.0.1:<port>`, and (if present) your Tailscale CGNAT (`100.64.0.0/10`) IPv4 interface.
- **DNS-Rebinding Protection** — Enforces a strict `Host` header allowlist (`127.0.0.1`, `localhost`, detected tailnet IP, plus any `--allow-host` names).
- **Read-Only by Default** — All endpoints are `GET`/`HEAD` except the two explicit action routes (`POST /api/runners/{name}/{action}` and `POST /api/board/move`), which require same-origin `Origin` and `X-Tyson-Action: 1` headers over TCP.

### `herdr` Desktop View

Includes a `tyson-loops` desktop mod and two-pane layout (`list` + `detail`) under `herdr/desktop/`, installable with `tyson install-herdr`.

## Architecture

```text
  [Coding Loops in hc / tmux]      [GitHub Projects & Actions via gh]
              │                                    │
              ▼                                    ▼
  ┌──────────────────────────────────────────────────────────┐
  │                       tyson hub                          │
  │  • Loop Monitor (/proc, run folders, transcripts, spend) │
  │  • GitHub Project Board Poller & Issue Cache             │
  │  • GitHub Actions Builds Poller & Runner Switcher        │
  │  • Commit Counter & Needs-You Aggregator                 │
  │  • HTTP JSON + SSE API + Embedded TYSON//OS Web UI       │
  └──────────┬───────────────────────────────┬───────────────┘
             │ Unix socket (0600)            │ Loopback + Tailnet (:7433)
             ▼                               ▼
   tyson top / status / log /         Browser (TYSON//OS) &
   watch / runner / web               herdr desktop view
```

## CLI Reference

| Command | Description |
| --- | --- |
| `tyson hub [--port 7433] [--allow-host name]... [--orgs a,b]` | Run the hub daemon, HTTP/SSE API, and TYSON//OS web UI |
| `tyson start <repo dir> <scope> [--note t \| --note-file f] [--knob K=V]... [--force] [--runner hc\|tmux]` | Start an autonomous loop for a repository and scope |
| `tyson stop <id> --after-step` | Signal a running loop to stop cleanly after its current step |
| `tyson attach <id>` | Attach to a loop's live `hc` or `tmux` terminal |
| `tyson top` | Launch the interactive Bubble Tea terminal dashboard |
| `tyson status [--json]` | Print a snapshot of all loops (table or raw `/api/loops` JSON) |
| `tyson log [--follow] [--repo r] [--loop id]` | Show or stream coordinator log lines |
| `tyson watch <loop>` | Stream live status and log updates for a single loop |
| `tyson web [--print]` | Open the web dashboard in your browser (or print local/tailnet URLs) |
| `tyson runner on\|off\|cancel-drain <name>` | Switch or drain a configured self-hosted GitHub Actions runner |
| `tyson install-herdr [--src .] [--dest dir] [--dry-run]` | Install the `tyson-loops` mod and layout into `herdr-app` |
| `tyson engine --loop <id> --log-dir <dir> [--note-file f --note-style positional\|flag] -- <argv>` | Internal wrapper used by `tyson start` to run and log an engine |
| `tyson version` | Print the binary version |

## HTTP & SSE API

All endpoints are served on the Unix socket and TCP listeners (`:7433` by default):

| Method & Path | Description |
| --- | --- |
| `GET /api/loops` | Snapshot of all active and recent loops |
| `GET /api/loops/{id}[?step=N]` | Detailed loop view, subagents, feed, and step replay |
| `GET /api/log[?loop=&repo=&since=&limit=]` | Coordinator event log entries |
| `GET /api/board` | Discovered GitHub Project v2 boards and items |
| `POST /api/board/move` | Move a GitHub Project item to another status |
| `GET /api/builds` | Active runs, recent history, and self-hosted runner states |
| `GET /api/builds/runs[?repo=&workflow=]` | Filtered workflow run history |
| `GET /api/builds/{id}/jobs` | Per-job and per-step breakdown for a CI run |
| `POST /api/runners/{name}/{on\|off\|cancel-drain}` | Control a self-hosted runner from `runners.conf` |
| `GET /api/needs` | Loops needing attention and `waiting-on-you` GitHub issues |
| `GET /api/brain` | Daily spend and commit counts per repository |
| `GET /api/events` | Real-time SSE stream (`loop`, `step`, `log`, `builds`, `board`, `needs`) |
| `GET /api/health` | Hub uptime, repo/loop counts, port, and tailnet address |

## Building & Running

### Prerequisites

- **Go 1.26+** (builds as a static binary with `CGO_ENABLED=0`)
- **`git`** and **`gh`** (authenticated GitHub CLI, for board/issue/CI polling)
- **`hc`** (`hc server start`) or **`tmux`** for running loop terminals
- **Node.js 20+** (only needed to run the frontend unit tests)

### Build

```bash
CGO_ENABLED=0 go build -o ~/.local/bin/tyson ./cmd/tyson
```

### Quick Start

```bash
# Start the hub daemon (optionally polling CI runs for your GitHub orgs)
tyson hub --orgs my-org

# Open the TYSON//OS web dashboard
tyson web

# Or watch everything from the terminal
tyson top

# Start a loop in a repository (using hc or --runner tmux)
tyson start ~/gitrepos/my-repo "feature-scope" --runner tmux
```

### Running the Hub as a systemd User Unit

```bash
cp dist/tyson-hub.service ~/.config/systemd/user/
systemctl --user enable --now tyson-hub
```

## Configuration & State Paths

Configuration files live under `~/.config/tyson/` (or `$XDG_CONFIG_HOME/tyson/`):

- **`ignore.conf`** — Repository folder names to exclude from board discovery, commit counts, and spend tracking (one per line; `#` starts a comment). Active loops are never hidden so they can always be monitored and stopped.
- **`boards.conf`** — Explicit GitHub Project v2 boards (`<owner>/<project-number>`, one per line).
- **`runners.conf`** — Self-hosted GitHub Actions runners controlled by the hub (`<org> <name> <local|ssh> [user@host]`).

Runtime and state files use standard XDG locations:

- **Socket:** `$XDG_RUNTIME_DIR/tyson-loop/hub.sock` (`0600`)
- **State:** `~/.local/state/tyson-loop/` (`loops/<id>/start.json`, `top-sizes.json`)
- **Cache:** `~/.cache/tyson-loop/issues.json`

## Testing

```bash
# Run the full Go test suite
go test -count=1 ./...

# Run the frontend unit tests
node --test internal/ui/app/*.test.mjs
```
