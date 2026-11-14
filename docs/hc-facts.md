# hc (herdr-core) facts for tyson-loop

Source: github.com/herdrdev/herdr-core @ c84d6e7 (v0.1.21 + unreleased). Local hc is 0.1.16.
Paths below are relative to the repo; `S` = crates/herdr-core/src. "0.1.16 ok" = confirmed in the local `hc schema`.
Version gaps 0.1.16 -> 0.1.21 (CHANGELOG.md): `terminal.run` `size`/`display` params (0.1.18); detached (setsid/nohup)
programs now SURVIVE kill/exit (0.1.19, see 3); `server restart --fresh` (0.1.20); `events.subscribe` `docs` filter is unreleased
(but `docs` param already in 0.1.16 schema). Treat the local socket API as 0.1.16; ask `hello.methods`/`rpc.discover`.

## 1. Client API
- Transport: Unix socket `$XDG_RUNTIME_DIR/herdr-core/<session>.sock` (here `/run/user/1000/herdr-core/default.sock`, mode 0700 dir),
  fallback `/run/user/<uid>/herdr-core/`, then state dir. Override: env `HC_SOCKET`, config `socket`. Session: env `HC_SESSION`
  (default `default`). docs/security.md "State and endpoints"; S/paths.rs:18-45. Terminal programs also get `HC_TERMINAL_SOCKET`
  (S/api/run.rs:217-222). `hc connect` = same protocol on stdin/stdout.
- Auth: none. Same-account access is the trust boundary (docs/security.md "Who can connect").
- Protocol: JSON-RPC 2.0, ONE JSON MESSAGE PER LINE, plain mode, no handshake needed (schema/README.md "Connecting"). Works with socat.
  Raw socket clients do NOT autostart a core (client.rs `require_existing`); the CLI does.
- `hello {framed:true}` switches to framed mode (needed only for `terminal.attach`): frame = `[channel u32 LE][kind u8][len u32 LE][payload]`,
  max 16 MiB; kinds DATA0 CREDIT1 CLOSE2 RESIZE3 FOCUS4 FACTS5 AUTOMATIC_INPUT6 (schema/README.md "Framed mode").
- Schema: `schema/hc.openrpc.json`, `hc schema`, or method `rpc.discover`. Errors: `{code:-32000,message,data:{kind,hint}}`;
  kinds incl. not_found, blocked, spawn_failed, unavailable, conflict. CLI exit codes: 3 not_found, 7 needs_target, 9 blocked, 11 finished (S/SKILL.md).
- Methods: hello, server.status/stop/restart, terminal.run/list/get/kill/rm/keep/label/read/attach/send/wait/keys/interrupt/put,
  templates.list, machine.exec, file.read/write/edit, doc.get/doc.set, events.subscribe, machine.*, rpc.discover.
- `terminal.list {all?:bool, labels?:{k:v}}` -> `{terminals:[Terminal], hidden_finished:n, machines:[]}`. Labels filter = AND of all given. Default: live only.
- `terminal.get {terminal}` (id `t7`, name, or `machine/t7`) -> Terminal; works on finished. Terminal fields (schema components): address, argv,
  cwd, name, labels, state("live"|"finished"), pid, exit_code, signal, reason, created_ms, finished_ms, status(root OSC7501 record|null),
  status_ms, records{id:Status}, reported, turn, title, parent, notify, keep, rm, die_with_parent, foreground{pid,name,argv,cwd}, cols, rows,
  screen("exact"|"inexact"), first_message, identity.
- `terminal.read {terminal, lines}` -> `{text, how:"screen"|"history"|"stitched", complete, why}`: visible screen plus `lines` of history; works on
  finished. For `working|blocked|error` full-screen apps returns screen only (`why`). `lines:0` = screen only. Plain text, no colors.
- `terminal.run` params: argv[] | line (shell string, `sh -c`), cwd, env{}, name (1-32 [a-z0-9-_.], unique among LIVE), labels{}, parent, no_parent,
  outlive_parent, no_notify, rm, keep, on, wait, timeout, size{cols,rows}, display (0.1.18+). Result = Terminal + {output, wait} when `wait`.
  Default (no wait via API unless `wait:true`; CLI waits unless `--bg`). CLI: `--name --cwd --on --label K=V --parent --no-parent --no-notify
  --outlive-parent --rm --keep --bg --timeout` (docs/commands.md "hc run"); NO `--env` flag in the CLI (only API `env`, and `hc exec --env`).
- ENV: the core builds the env, not the caller (S/api/run.rs:113 `child_env(program_env(), p.env)`, 226-251): core's env, minus identity vars, plus
  TERM=xterm-256color COLORTERM=truecolor TERM_PROGRAM=ghostty, plus HC_TERMINAL_ID, HC_TERMINAL_SOCKET, HC_SCOPE (cleanup token), PWD=cwd, HC_SESSION,
  then the API `env` map merged on top (`platform::merge_env`). So a Go hub should pass per-loop env (PATH, WSL_INTEROP, etc.) in `terminal.run.env`.
  `env` is stored as `restart_env` for kept-shell recovery (run.rs:173). README: `hc server restart --fresh` re-captures the core's own env.
- `terminal.kill {terminal}` -> Terminal (observed result). Sequence HUP, wait 500ms, TERM, wait 500ms, KILL, wait 2s (S/runtime.rs:885-897).
  Signal goes to `killpg(program pgid)` AND the pty's foreground pgid (S/platform/unix.rs:750-758). No cgroup kill. See 3 for setsid children.
- `terminal.label {terminal, labels}`: free-form, set/remove (empty value removes, terminals.rs:~370). Settable after start. `terminal.rm` only finished.
- `terminal.wait {terminal|children, output, timeout}` -> `{ended, reason(status|exit|output|timeout|message|not_started|children), status, exit_code, signal, turn}`.
  Default check-in 180s (config `wait_timeout`). A plain program with no 7501 is "working" until exit. `output` matches text printed AFTER the wait starts.
- `terminal.send` pastes text+Enter (waits for human draft up to 60s; refuses `blocked` unless force). `keys`, `interrupt` (esc if it reports status else ctrl+c).
- Events: `events.subscribe {terminal?, children_of?, labels?}` (0.1.16 schema has no `docs` param) -> `{seq, terminals:[snapshot], channel?}`. Plain mode: connection then
  carries only notifications: `{"method":"event","params":{"seq","type","terminal":"t7","data":{}}}`, `heartbeat {seq}` every 15s, `missed {seq,terminals}`
  (fell behind -> re-snapshot; drop events with seq <= snapshot's). schema/README.md "Events".
  Types/data: created(whole Terminal) | lost{reason,exit_code,signal,finished_ms:null} | restarted(Terminal) | keep{keep} |
  finished{reason,exit_code,signal,finished_ms} | removed{} | status{status,records,reported} | turn{turn,state} | title{title} |
  labels{labels,[record]} | size{cols,rows} | foreground{pid,name,argv,cwd}|null | doc{name,version} (no terminal).
  `status` is emitted (cleared) just before `finished`. `seq` restarts with each core process -> re-snapshot after reconnect. Label filter: a terminal that stops
  matching still sends its `labels` event. There is NO output event; output = `terminal.read`/`wait --output`/an attach stream.
- Attach stream (framed): `terminal.attach {terminal, observe:true, history:N, resize_notifications}` -> `channel`; raw PTY bytes after a first paint; CLOSE on exit
  `{reason,exit_code,signal}`. Flow control: 256 KiB credit, >4 MiB behind -> repaint (loses bytes). No resume position (issue #233).
- doc.get/doc.set {name,value,version}: CAS JSON blobs up to 1 MiB, persisted in `docs.json`, survive restart; fire `doc` events. Usable as a tiny shared store.

## 2. OSC 7501 (Program Status Protocol)
- Only status source; core never infers from screen, has no per-agent logic (AGENTS.md "Rules", CONTRIBUTING.md:5). No spec file in the repo
  (parser lives in vendored Ghostty, submodule empty); format reconstructed from S/status.rs `encode` (lines 44-57) and tests:
  `ESC ] 7501 ; state=<s>[:id=<id>][:kind=<k>][:progress=<0-100>][:app=<name>][:title=<base64>][:msg=<base64>] ESC \`  (fields `:`-separated; ST terminator).
  bash: `printf '\033]7501;state=working\033\\'` (tests use exactly this, tests/common/mod.rs:18).
- states: idle, working, done, blocked, error, clear. kind (blocked only): permission|question|auth. progress 0..100 (working/blocked).
  Root record = no `id`; `id=a/b` makes child records (max 256, oldest evicted); `state=clear` clears root (all) or that id and its `id/` children.
  Query: program prints `ESC]7501;?ESC\` and reads back `...7501;?:states=...` reply (tests/m4.rs ~172-192; answered once by core).
- Semantics: `turn` counter +1 whenever root leaves `working` (any way, incl. exit); `status_ms` moves only on word change; `stuck` news when entering
  blocked/error. On program exit status is reset (null). On Unix, status also clears when the root interactive shell regains the foreground
  (S/SKILL.md "Status, recovery"); `bash script.sh` wrapped directly keeps status while tools run.
- Claude Code: the repo does NOT say Claude Code emits it natively; README only says "Agent-specific status support belongs in the program or its
  integration". Claude Code appears only as test data (`app: "claude-code"`, status.rs:239). Unverified: whether claude 2.x emits 7501 on its own;
  test locally (`hc run --bg claude`, then `hc get` -> `reported`). The step-loop script can emit 7501 itself (cheap, deterministic).
- `reported:false` + `status:null` = program never spoke; `hc wait` then treats it as working until exit.

## 3. Lifetime
- Linux: core = `hc-serve-*.service`, holders = `hc-hold-*.service`, both systemd USER services (S/platform/systemd.rs:1-5, KillMode=process line ~266).
  Holders own the PTYs/programs; core restart/update/crash leaves programs running; next core adopts them (S/runtime.rs). `server restart`, `hc update`:
  "Running terminals keep running"; screens saved first. `hc update` also restarts an older core.
- Survives: `hc update`, `server restart`, SIGTERM of core, ssh/login close (needs linger; core tries `loginctl enable-linger`, `hello.keeps_running_after_logout`),
  Windows app (Herdr) close - core is separate. Does NOT survive: `server stop` (programs ended, `reason: server_stop`; only `keep` terminals get new shells at next start),
  machine/WSL reboot or WSL shutdown (systemd user manager dies, all processes die; non-kept terminals become `finished`, reason `holder_lost`/`host_shutdown`/`stopped_by_restart`
  (S/runtime.rs:164,345,617); `keep` ones come back as a BARE SHELL, never re-running the command (README "Run it and come back"). Core is not auto-started at boot:
  next `hc` CLI command autostarts it; a raw-socket client must run `hc server start` itself (client.rs).
- Env: updates/restarts keep the core's ORIGINAL env (0.1.19+); `server restart --fresh` re-captures. Saved env expires after 3 min.
- `--keep` (`terminal.keep`): replace a LOST program (died by signal w/o exit code, holder lost, reboot) with a shell in last cwd; backoff 1.5,3,6,12,30,60s; exit with code or
  explicit kill stay final. Not a restart of the task. For tyson-loop: don't use keep to resurrect loops; use `lost`/`finished` events and relaunch from the hub's own state.
- Finished terminals: record kept; retention = 24h after finished (or after the live parent saw it), max 500 finished, oldest evicted (S/terminals.rs:9-10, 376-407);
  pruned when one finishes, at core startup, and on every list. `hc rm` / `--rm` earlier. `terminal.read` works on finished via a saved screen snapshot file
  `<state>/screens/` (S/runtime.rs:225,797,823). Unseen-by-live-parent finished terminals are kept; `--no-parent` terminals use plain 24h.
- History: per live terminal in core memory, ghostty scrollback capped at `history_mb` (config.toml, default 5 MB of terminal cell storage, S/config.rs:28,74) - NOT raw bytes;
  heavy `claude -p` logging will wrap it; set `history_mb` (e.g. 64) and still tee loop output to the repo's own log files. Holder keeps a 1 MiB raw tail (holder.rs:15) for crash
  recovery. History to disk only as the screen snapshot at finish / at planned restart (runtime.rs:797,992); after a core CRASH `screen:"inexact"` and older history may be gone.
- Kill vs detached: 0.1.16 locally ended a setsid child, but from 0.1.19 on exit/kill/stop do NOT sweep detached (nohup/setsid) descendants; they hang up the terminal and end the program + foreground
  job only. Terminals "kept through an update retain their old holder's behavior". Only an unexpected holder loss sweeps by `HC_SCOPE` token (S/sweep.rs). Expect orphan `claude -p`
  subagents after kill post-update: the hub must reap via its own process group/`HC_SCOPE` or have step-loop trap HUP/TERM and kill its group.
- cgroups: all terminals of a holder share one cgroup; systemd-oomd under memory pressure killed a whole holder (45 sessions) - open issue #189.

## 4. Parent/child
- Parent = `terminal.run.parent` or the caller terminal (`caller` = HC_TERMINAL_ID) ; recorded once at start (`parent`). Children end when parent's program ends unless
  `outlive_parent` (`die_with_parent` flag; S/api/run.rs:125-149, notes.rs Job::Orphaned). `no_parent` => no parent, no notes, never reaped with anyone. Hub started from systemd/CLI outside a terminal has none anyway.
- Notes: news about a child (turn ended, blocked/error, exit) is typed into the parent agent's input as `<hc from="t7 name">...</hc>` when the parent can take it
  (notes.rs). Disable per terminal: `no_notify` (`--no-notify`); globally: `notes = false` in `~/.config/herdr-core/config.toml` (config.rs:26-29: "hc types nothing on its own").
  Tunables: `notes_quiet` (3s), `draft_wait` (60s). A hub with no parent never gets typed notes; `no_notify` is for loop terminals started by a terminal.
- `terminal.wait {children:"all"|"any"}` waits on the caller's (or `terminal`'s) children; `children_of` filters events. Limit: SKILL.md says timeout default 180s, can return early on `message`.
- No documented limit on live terminals; 500 finished cap. Names unique among live only; ids `tN` come from a monotonic counter `next_id` (terminals.rs:257).

## 5. Stability / known issues
- "Preview, protocol generation 1, version 0.x" (schema/README.md). API only grows: `schema/released.openrpc.json` + test fail on breaking change; real break = new generation.
  Releases roughly every 2-4 days (0.1.14..0.1.21 in 3 weeks); behavior changes have happened in patch releases (0.1.19 detached-process survival; 0.1.20 env handling).
  Pin and re-run `hc schema` on update; call `hello` and check `generation` and `methods`.
- Open issues relevant to us (gh issue list): #189 oomd kills the whole holder; #233 attach has no resume (reattach loses/replays output); #267 turn ended on API error
  reported blocked/error above an empty prompt, `send` refuses (matters if claude TUI were used; `-p` unaffected); #201 per-read poll cost on sustained output;
  #247 peer-line event fan-out (remote machines only). #249 (registry writer dies on full disk, new terminals fail until core restart) is fixed on main (persistence.rs uses `let _ = writeln!`)
  but present in 0.1.17-0.1.21 releases per issue text; a full disk blocks `terminal.run` -> hub should treat "registry writer stopped" as core-restart-needed.
- Output volume: core parses every byte through libghostty; bounded memory by history_mb; no per-terminal output rate limit documented. Many terminals: user report of ~45 Claude sessions in one holder.
- Core writes registry (`terminals.json`) through a background writer, not under the lock (0.1.17 fix). Logs: `core.log`, `holder.log` in `~/.local/state/herdr-core/default/`.
