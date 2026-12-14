# tyson-v1

The original sci-fi **TYSON//OS** edition — one place to run, watch, and manage autonomous coding loops across repositories: a Go daemon (`tyson hub`), a 3D/HUD sci-fi web dashboard, a terminal UI (`tyson top`), a CLI, and a `herdr` desktop view.

![TYSON//OS Demo](docs/screenshots/demo.gif)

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

## Building

```bash
CGO_ENABLED=0 go build -o ~/.local/bin/tyson ./cmd/tyson
```

## Running

If using `hc` as the terminal runner, start it first (`hc server start`); alternatively pass `--runner tmux`.

- `tyson start <repo dir> <scope>` — start a loop
- `tyson stop <id> --after-step` — stop a loop cleanly after its current step
- `tyson attach <id>` — attach to a running loop's terminal
- `tyson top` — interactive terminal dashboard
- `tyson hub [--orgs org1,org2]` — serve the API and TYSON//OS web dashboard on port `7433` (loopback, Unix socket, and optional Tailscale `100.64.0.0/10` interface)

### Configuration

Config files live under `~/.config/tyson/` (or `$XDG_CONFIG_HOME/tyson/`):

- `ignore.conf` — repository folder names to exclude from board discovery, commits, and spend (one per line; `#` starts a comment). Active loops are never hidden so they can always be monitored and stopped.
- `boards.conf` — explicit GitHub Project boards (`<owner>/<project-number>`, one per line).
- `runners.conf` — self-hosted GitHub Actions runners (`<org> <name> <local|ssh> [user@host]`).

### Running the hub as a systemd user unit

```bash
cp dist/tyson-hub.service ~/.config/systemd/user/
systemctl --user enable --now tyson-hub
```

### herdr desktop view

`tyson install-herdr [--src .] [--dest <dir>] [--dry-run]` installs the `tyson-loops` mod and layout into your `herdr-app` config directory.

## Testing

```bash
go test -count=1 ./...
```
