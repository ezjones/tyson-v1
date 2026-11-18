# tyson-loop

One place to run, watch and keep every tyson loop going, across repos: a Go daemon (`tyson hub`) that owns the
loops, a web page for the phone, a herdr desktop view, and a CLI.

- Design: `docs/superpowers/specs/2026-11-14-tyson-loop-design.md`
- Edge cases found in the running loops: `docs/edge-cases.md`
- herdr desktop mockup (sample data): `herdr/desktop/`

## Running it

Build: `CGO_ENABLED=0 go build -o ~/.local/bin/tyson ./cmd/tyson`

hc must already be running (`hc server start` starts it). Then:

- `tyson start <repo dir> <scope>` starts a loop; `tyson stop <id> --after-step` stops it after its current step;
  `tyson attach <id>` attaches to its terminal.
- `tyson hub` serves the read-only API and the TYSON//OS web page (`/`, assets under `/static/`) on port 7433. Old links `/?loop=<id>`, `/?view=log` and `/os` redirect to the new routes.

`~/.config/tyson/ignore.conf` (under `$XDG_CONFIG_HOME` if set) lists repo folder names to leave out, one per line (`#` starts a comment; bad lines are skipped and logged).
An ignored repo is left out of the Backlog boards found from its `tools/loop.conf` and of the Brain commits and spend; a `boards.conf` line still adds a board explicitly, and Loops/Home are NOT filtered, because the hub is where loops are stopped.

### Hub as a systemd user unit

    cp dist/tyson-hub.service ~/.config/systemd/user/ && systemctl --user enable --now tyson-hub

Installing and starting the unit is your call. A step never runs `systemctl`.

### herdr desktop view

`tyson install-herdr [--src .] [--dest d] [--dry-run]` copies the `tyson-loops` mod (without the sample `data.js`)
and layout into the herdr app config. Without `--dest` it uses the single `/mnt/c/Users/*/.config/herdr-app`;
with several matches it asks for `--dest`. `--dry-run` only prints the paths.

### Phone

Open `http://<tailnet>:7433/` on the phone. In WSL mirrored mode this may need a Hyper-V firewall inbound rule for
the port, which only you can check.
