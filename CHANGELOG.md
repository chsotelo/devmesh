# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.17.1] - 2026-12-23

### Fixed

- **A Linux machine could stay out of the mesh after a boot or a WireGuard restart.** When the
  system gave WireGuard a port from 60000 to 60999 (about 1 start in 30), the machine's own
  firewall took the hub's answers for mosh traffic from outside and dropped them.
- A machine could take a very long key list with an invalid line as valid (open mode), when
  the check stopped at that line before reading the rest.
- Updating a Linux machine printed a tar warning for every file of a bundle made on a Mac.
- The error for a connection opened with an old key says how to close it.

## [0.17.0] - 2026-12-23

### Security

- **The owner signs with a key of its own (`dm trust rekey`).** Approvals and client bundles were
  signed with the same passphrase-less key the owner logs in with, so a shell on that device was
  enough to copy it and approve anything. `rekey` makes a signing key protected by a passphrase,
  signs everything again with it, replaces the login key and revokes the old one. Run it once on
  the owner device; `dm trust status` warns until then. Approving and removing then ask for the
  passphrase, in a terminal.
- **`dm peers off`** keeps the other machines of the mesh from logging in to this one; phones and
  tablets still can. A compromised machine could log in to every other one.
- Removing a machine revokes its host key too. Its old host signature could be used, by a
  compromised hub, under a name that was given again. A removed device needs new keys to come
  back: the hub refuses the revoked ones without spending the code.
- A connection to the hub's admin channel is tied to the key that opened it. One left open by a
  removed device acted as the next device given the same name.
- The hub filters what reaches Macs, phones and tablets (ping, 22, 8022 and `HUB_DEVICE_PORTS`),
  and cuts off devices waiting for approval. **A service of a Mac that others reach directly
  through the mesh needs its port in `HUB_DEVICE_PORTS`** (or `dm port`).
- The join installs iptables where it is missing, and `dm mesh` and the panel say when the mesh
  firewall is not active. Before, they said every other port was blocked.
- A hub without Docker no longer forwards mesh traffic to its other networks.
- Releases are built with a supported Go, and the workflows pin every action to a commit.

### Fixed

- `dm rm` stopped without a word on an approver that had never approved a device itself.

### Upgrading

- A device with a connection to the hub open while the hub is updated gets "this connection's key
  is no longer the one of…" until it closes (two minutes idle), or `ssh -O exit hub-admin`.

## [0.16.3] - 2026-12-09

### Security

- **A stolen cookie no longer opens the panel.** Browsers send a cookie to every port of a
  host, so a program listening on another loopback port (another app on a phone, another user
  of a computer) could get the browser to hand over the panel's session cookie, read the
  session's token from any page and then act as the user: forward a machine's ports to itself,
  wake or remove machines, send files, invite and approve devices. A session is now the cookie
  and a key that the browser keeps for the panel's exact address (port included) and that is
  never written into a page; fragments and changes need both. **Every browser signs in again
  once** (`dm ui`) after updating.
- `dm door open --only` without a valid machine name now refuses to open the door. Before, an
  empty or missing name opened it to every approved machine.
- What Android's share sheet hands to Termux is never read as an option (`dm share --`), and
  shared text is never read as a file name (`--text`): a text naming a file on the phone, such
  as its private key, travelled as that file.
- The panel refuses to start when another program holds its IPv6 loopback address, where the
  friendly name may lead first; before, it started on IPv4 alone.
- The join line from the hub is passed to `qrencode` after `--`.

## [0.16.2] - 2026-12-09

### Fixed

- Send → "Continue" answered "forbidden". The panel's pages ask browsers not to reveal where a
  request comes from, so the browser posted the form with `Origin: null`, and the upload was
  refused as if it came from elsewhere. The browser's own statement that the form is the
  panel's, plus the session's token, is what is checked now.

## [0.16.1] - 2026-12-09

### Added

- Settings → Version: a "Check now" button that asks the hub at once, an "Update to X" button
  whenever a newer version is there, and a switch to turn automatic updates on or off for the
  device (its choice is kept by the panel; signed mode is still required for them).

## [0.16.0] - 2026-12-09

### Added

- **Knocking on a door (`dm knock`).** A phone's door used to be opened ahead of time, by
  guessing that a machine would need it. Now the machine asks: `dm knock tablet 20m need the
  screenshots` (or the Knock button of the panel). The device shows who asks, for how long and
  why; one tap lets that machine in, and only that machine, for that time. The command waits
  for the answer, so an agent can knock and go on when it is let in. The request is signed with
  the machine's own key and checked on the device against the approver-signed bundle before
  anything is shown; the hub only carries it and pushes a notification that opens the panel.
- `dm door open [time] --only <machine>` opens a door for one machine instead of all of them,
  and the panel says who an open door lets in.
- **Sending files from the panel.** A Send page: pick files, then tap the machine; they land in
  its `~/devmesh-inbox`. On Android the installed panel is a share target, and `Share > Termux`
  does the same (`dm share <file>`): what you share from any app arrives on that page ready to
  send. Links and text shared that way travel as a small text file.
- **Phones and Macs update by themselves again.** The panel, which is always running, asks the
  hub every 30 minutes and installs a newer client when the device is in signed mode (the
  bundle is verified against its approvers first). Settings shows the version, what the hub
  offers, and an "Update now" button where the update is not automatic. A page left open
  reloads itself when the panel under it was updated.

### Changed

- **The panel answers in milliseconds.** Every page is drawn from the last answer the panel
  got from `dm` and that answer is refreshed in the background, instead of each page waiting
  for commands that take a second or more on a phone. What an action changes is shown at once.
  Stylesheets and scripts are served under a fingerprinted address the browser keeps for good,
  instead of being re-checked on every page.
- On a tablet held upright the device cards use two columns.

### Fixed

- Since 0.13 nothing updated a Mac or a phone automatically (the update ran when the old
  workspace opened, and that went away with it); the documentation still said it did.

## [0.15.4] - 2026-12-09

### Fixed

- The panel installed as an app on a phone or tablet answered "forbidden". A page was served
  to a visit started outside the panel only when the browser described it in one exact way,
  and an installed app does not. A page is now refused only when another site loads it into
  a frame, a script or an image.

### Added

- Every request the panel refuses is written to `panel.log` (in its state directory) with
  what the browser said about it, so the reason for a refusal can be read instead of guessed.

## [0.15.3] - 2026-12-09

### Fixed

- On Android the panel opened but showed "devmesh did not say why" and no devices: it could not
  run `dm` at all. `dm` starts with `#!/usr/bin/env bash`, a path Android does not have; Termux
  makes that work only for programs that load its library, and the panel is a static binary.
  The panel now runs `bash dm ...` everywhere, and a client that cannot be run is reported as
  such, with the system's reason.

## [0.15.2] - 2026-12-09

### Fixed

- `dm ui` on a phone or tablet opened the sign-in page instead of the panel. The link reaches
  the browser from another app (Termux), browsers treat that visit as started by another site,
  and the session cookie (`SameSite=Strict`, set half way through a redirect) was not sent
  with it. Signing in now ends on a page of its own that goes on to the panel, and the cookie
  is `SameSite=Lax`, so a visit that starts outside the panel is signed in too.

## [0.15.1] - 2026-12-09

### Changed

- The web panel is always running, at `http://devmesh.localhost:7373`. Installing or updating
  the client sets it up as a service of the user: a systemd user unit on Linux
  (`devmesh-ui.service`), a launchd agent on macOS (`net.devmesh.ui`); on Android, where Termux
  has no services, it starts with the first Termux shell and, with Termux:Boot, with the phone.
- `dm ui` no longer holds the terminal: it starts the panel in the background if needed and
  opens the browser already signed in. `dm ui serve` is the foreground form; `dm ui status`,
  `start` and `stop` are new.
- `devmesh.localhost` is answered next to `127.0.0.1` and `localhost` (names under `localhost`
  mean this device and need no configuration), and the panel also listens on `::1`.
- A browser stays signed in for up to a year (90 days without use) instead of 30 days (7).
  A panel running as a service prints no sign-in link.

## [0.15.0] - 2026-12-09

### Added

- `dm ui`: the mesh in a browser tab. Fleet (which machines are on, wake, suspend, power off),
  doors into phones, ports, devices (add, approve, remove, trust) and settings, in English and
  Spanish, light and dark, for phones and desktops; it can be installed as an app from the
  browser. It is a Go server (`ui/`, standard library only) that listens on `127.0.0.1` only,
  opens with a one-time link (`dm ui link` prints a new one), and does what `dm` does, as you.
  `dm ui --demo machine|phone` shows it with made-up devices. See `ui/README.md` and "The web
  panel" in `docs/SECURITY-MODEL.md`.
- `dm _ui <verb>`: the non-interactive interface the panel is built on (rows of tab-separated
  fields, validated arguments, no key ever printed).
- The client bundle can carry the panel for linux-amd64, linux-arm64, darwin-arm64,
  darwin-amd64 and android-arm64 (`make ui-dist`); each device installs the one that fits it.
  `make hub` builds them when Go is installed and ships the shell client alone when it is not.

### Changed

- `dm port`, `dm add` and `dm rm` share their non-interactive part with the panel
  (`dm_port_start`, `dm_add_request`, `dm_rm_device`). What they do and print is the same.

## [0.14.0] - 2026-11-14

### Added

- `dm door open [30m|2h] | close | status`: a door into a phone or tablet, opened on demand, so
  an agent on one of your machines can see and move its files (`ssh <device>-door`, rsync, scp).
  It is a private sshd in Termux that listens only on the device's mesh address, accepts only
  the client keys of machines an approver signed (each pinned to its mesh address, `restrict`:
  no forwarding, agent or pty), and closes by itself (1 minute to 4 hours; also when Termux is
  killed). Signed mode only, and never on an approver device (a machine let in gets a shell and
  could copy its signing key). The door presents the device's approver-signed client key as its
  host key, so machines check it against the signed bundle: `dm refresh` on a machine writes
  `~/.ssh/config.d/devmesh-door` (one `<device>-door` alias per phone) and the matching
  `devmesh-door-<device>` known_hosts lines. On a machine, `dm door` lists which doors are open.

### Security

- Bundle verification: a `client <name> <key>` line was accepted without a signature whenever the
  key was any approver's key, whatever the name. It is now accepted that way only under that
  approver's own name, so the hub cannot attach an approver key to another device.

## [0.13.2] - 2026-11-13

### Security

Fixes from a full security audit of 0.13.1 (independently verified findings).

- Machines with Docker: ports Docker publishes were reachable from any mesh peer (including a
  device still pending approval, and the hub), because the mesh firewall only filtered `INPUT`.
  A new chain `DEVMESH-FWD`, hooked from `DOCKER-USER`, applies the mesh allowlist to them.
  `dm update` on Linux machines applies it.
- Hub: a device pending approval could remove any machine or non-last approver, invite, and push
  notifications. Once the hub has approvers, a pending device can only read and remove itself,
  and only an approver can remove another device.
- Hub: the notification throttle was keyed by a caller-chosen project name; a device now sends at
  most `NOTIFY_BURST` (5) notifications per `NOTIFY_EVERY`.
- Trust: `dm trust pin` could re-admit an approver that this device had revoked if the hub still
  listed it, and its key could then sign updates. Revoked keys are now dropped when trust is
  rebuilt and never verify any signature, updates included.
- Trust: a host-only approval recorded the hub's (unconfirmed) client key in the local approval
  log, which `dm rm` trusts when signing a revocation. Only keys the user confirmed are logged.
- Trust: removing an approver that had signed revocations made every device that joined later
  reject all bundles. A revocation set that an epoch signed by a current approver commits to is
  now accepted as a whole.
- Hub: the address of a removed device is quarantined and reused last, so a Herdr app key left on
  an offline machine (pinned with `from=<ip>`) does not match the next device.
- Termux: a join killed by Android during the WireGuard import could leave the config, private
  key included, in Download. Every install and `dm update` now removes it.
- Enrollment: the hub's reply fields are validated before they are written to `node.conf`.

## [0.13.1] - 2026-11-13

### Fixed

- `dm approve`, `dm add`, `dm rm`, `dm devices`, `dm trust` and `dm update`: their read-only
  `ssh` calls to the hub read stdin, so an answer passed through a pipe (the fingerprint tail)
  was swallowed and the check failed. They now use `ssh -n`.
- Joining from a fresh Termux could look stuck: its first package upgrade may ask whether to
  replace a config file, and that question was hidden. The output stays visible and existing
  config files are kept without asking.

## [0.13.0] - 2026-11-13

devmesh is now the network under Herdr (https://herdr.dev): it reaches, wakes and joins your
machines; Herdr runs the terminals and agents on top. Herdr stays optional.

### Added

- `dm use <machine> [--cwd DIR] [--attach] [-- command...]`: runs a command (default: a shell)
  in a Herdr terminal on that machine, waking it first when it is asleep (Wake-on-LAN, up to
  `DM_USE_WAIT` seconds, default 180). Needs herdr-core on the machine; devmesh never installs it.
- `dm power <machine> [status|wake|suspend|off]`: the power control that only the Go panel
  offered. Suspend and off keep the rule that another machine on its LAN must be able to wake it.
- `dm herdr allow <device> <key>`, `revoke`, `ls`: the Herdr mobile app's SSH key on every
  machine, usable only from that device's mesh address and without forwarding. The whole line
  the app shows can be pasted. `dm rm` revokes it too.

### Removed

- Everything that duplicated Herdr: the panel and workspace (`dm` with no arguments now prints
  help), the Go panel (`tui/`, `dm-tui`, `make tui`, `make demo`), `dm new`, `dm list`,
  `dm who`, `dm close`, `dm claude` and its idle reaper, `dm agent`, `dm watch`, `dm vscode`,
  the Claude hooks example, and the shell integration's tmux autostart and resume line (it
  only adds `m` = `dm go`). `dm go` stays as the plain terminal for Termux and path B.
- `dm update` cleans what older clients installed: the Go panel binaries, the hooks folder, the
  reaper timer (Linux) or agent (macOS). `dm agent` and `dm _vscode-shell` still answer (doing
  nothing, or starting the login shell) so old Claude hooks and VS Code profiles do not break.

## [0.12.3] - 2026-11-02

### Fixed

- A terminal of a machine that does not answer (asleep, off, offline) printed "Connection
  lost. Reconnecting in 3 s…" over and over. It now says once that the machine is not
  answering, keeps retrying by itself (3, 6, 12, 24, then every 30 s; any key retries now)
  and `w` sends Wake-on-LAN. A link that drops while the machine still answers reconnects as
  before.
- Path L (same LAN): one slow answer no longer sends the traffic through the hub for 10
  minutes. The LAN is tried twice (1 s, then 2 s) and, once given up, tried again after 2
  minutes.

## [0.12.2] - 2026-11-01

### Fixed

- `dm notify`: the kind of push comes from Claude's `notification_type`, not from any word
  "permission" in the payload; a symlinked `~/.claude/settings.json` stays a symlink (its
  target is edited); another tool's `… _notify` hook is no longer taken for devmesh's.
- Hub `notify`: the same message for a machine and project is sent at most once every
  10 minutes (`NOTIFY_EVERY`; Claude repeats its idle prompt), and the project must be a plain
  name (`[a-z0-9_-]`, up to 30 characters).

## [0.12.1] - 2026-10-31

### Fixed

- A sleeping Mac sent "down" and "back" every ~15 minutes (Power Nap wakes it for seconds):
  the hub now reports a machine back only once it stays up for 5 minutes (`RECOVER_AFTER`).
- `dm notify` pushed while the user was at the machine: nothing is sent when its keyboard
  or mouse (macOS, GNOME) or any tmux client was used in the last 2 minutes
  (`DM_NOTIFY_AWAY`).

## [0.12.0] - 2026-10-31

### Added

- `dm notify on|off|status`: when a Claude Code session asks for permission or waits for an
  answer, the hub pushes "Claude on <machine>: <project>" to the ntfy app. It is Claude's
  `Notification` hook (`dm _notify`), added next to the user's own hooks. The hub's new
  `notify claude <project> perm|wait` admin command writes the text itself: a device only
  picks which fixed message is sent.

## [0.11.6] - 2026-10-28

### Added

- When Claude Code ends in a devmesh terminal (`/exit`, Ctrl+C, stopped), the
  `claude --resume <id>` line it printed (with its `cd …` when Claude adds one) is typed at the
  next prompt: Enter resumes, Ctrl+C drops it. zsh and bash, inside tmux. Only a plain path and
  a session id taken from the screen ever reach the prompt. The same after a session resumed
  from an asleep terminal ends.

## [0.11.5] - 2026-10-27

### Fixed

- Resuming a Claude session (Enter on an asleep terminal, or Resume in the panel) opened it in
  the last subfolder it worked in instead of the folder it started in. Claude then asked to
  trust that folder and could not find the conversation there ("This conversation is from a
  different directory"). It now resumes in the folder the session started in.

## [0.11.4] - 2026-10-27

### Changed

- A Claude session stopped after 2 h idle no longer leaves a bare shell prompt: its terminal
  stays, asleep, showing the session name, and Enter resumes it right there (same folder,
  whole conversation); afterwards the terminal is a normal shell. Only a pane that is back
  at its shell is replaced. If the session was resumed or moved elsewhere meanwhile, Enter
  only says so.

## [0.11.3] - 2026-10-27

### Fixed

- A Claude session can move back and forth: a move removes the source's copy of the
  transcript, and a stale copy left by an earlier move is replaced when the incoming history
  starts with it byte for byte (any other copy is still refused).
- A moved session that had not written on its new machine yet kept the other machine's folder:
  it could not be resumed or moved again ("outside the projects folder"). Its folder is now
  the project under this machine's projects folder that the transcript is stored for.
- After a move the workspace follows the session to the other machine's window, so Claude's
  "trust this folder?" question (whose default exits) is seen and answered.

## [0.11.2] - 2026-10-27

### Changed

- The workspace sidebar follows the approved design: one line per Claude session (name, then
  "working" or the idle time), a head line with the machine and ⏻, and a compact footer
  (New, Terminals, History). The open session's title, Stop and Move are buttons in the top
  bar. With no session open, the right pane says "Choose a session on the left" instead of
  showing a terminal; Terminals keeps the terminal view.

### Fixed

- On Linux, `dm _claude` stopped as soon as one Claude session was running (a false test
  ended the RSS loop under `set -e`), so the machine looked outdated and listed no sessions.

## [0.11.1] - 2026-10-27

### Fixed

- Moving a Claude session failed with "Could not complete the action": the path probe in
  `dm_run` (ssh ... true) read the transcript meant for the remote import, so the destination
  got an empty stream.

## [0.11.0] - 2026-10-27

### Added

- Claude sessions in the workspace sidebar: each machine's sidebar lists its running Claude
  Code sessions by the name you gave them (`claude --name`), with one word of state
  (working / waiting / idle time). Selecting one shows it in the right pane. Read from Claude
  Code's own session registry, so no hooks are needed.
- Stop, resume, new and move: `Stop` ends a session and frees its memory, and it stays in
  `History âº` (searchable) to resume where it left off. `ï¼ New` starts `claude --name` in a
  project folder. `Move to <machine>` stops a session on one machine and resumes it on
  another with the full conversation, so the other machine does the work. Moving refuses
  when the project has uncommitted changes or the other machine's checkout differs.
- Idle Claude sessions running inside devmesh stop by themselves after 2 hours
  (`DM_CLAUDE_AUTOSTOP_MIN`, 0 disables), on Linux (user timer) and macOS (LaunchAgent).
  Sessions started elsewhere, such as a VS Code terminal, are never touched.
- `â»` in the sidebar: suspend, power off (Linux, with a second confirmation) and wake.
  Only offered when the machine can be woken again from here: another online machine must
  share its trusted LAN and Wake-on-WLAN must be on. A machine never powers itself off.
  Linux nodes get a polkit rule that lets the enrolled user suspend and power off, and
  Wake-on-WLAN on the trusted network's WiFi connection.

### Changed

- The workspace sidebar is wider (32 columns) to fit session names.
- With nothing shown, the workspace never opens a Claude session by itself (it would attach
  a second, smaller client to a session in use elsewhere and shrink it).

## [0.10.0] - 2026-10-26

### Added

- Path L, same LAN: on a network a machine trusts, devices on it connect straight to the
  machine instead of going around through the hub (on a home WiFi, ~9 ms instead of ~50 ms
  and more). `sudo devmesh-node lan trust` trusts the network the machine is on now, by
  subnet and router MAC (a cafe with the same range does not match);
  `sudo devmesh-node lan forget` undoes it; `devmesh-node lan status` and `dm mesh` show it.
  Devices learn the address from the machine itself and use it with the same pinned host
  key; a stale address or another host fails and `dm` falls back to paths A/B. mosh works
  on path L too.
- `devmesh-lan.timer` (every minute) follows the network: on a trusted LAN sshd also binds
  the LAN address and the `DEVMESH-LAN` chain accepts that subnet on that interface; on any
  other network sshd is bound to the devmesh IP and localhost only, as before, and
  `DEVMESH-LAN` drops ssh/mosh outside the mesh.

### Changed

- `dm update` and unattended updates re-render the sshd config of Linux machines and roll it
  back if sshd rejects it or does not restart with it.

## [0.9.16] - 2026-10-25

### Fixed

- Creating a terminal on a phone no longer jumps to another terminal halfway: the list
  waits about 20 seconds (was 6) for a terminal that is still connecting before it
  shows another one, which cut the new connection.
- A machine where mosh failed right away is reached over ssh for a day. Each failed try
  cost a full extra ssh login when opening a terminal and left a mosh-server behind.

## [0.9.15] - 2026-10-25

### Added

- Automatic updates, in signed mode only: every device installs a newer client bundle as
  long as an approver signed it. Linux machines check every 30 minutes as root
  (`devmesh-update.timer`, `devmesh-node update`, verified against the root-owned
  `/etc/devmesh/allowed_signers`); Macs and phones check when `dm` opens (at most every
  10 minutes, `DM_AUTO_UPDATE=0` turns it off) and start again on the new version.
- The hub serves the signed bundle on the machines' tunnel channel (`dist-version`, `dist`,
  `dist-sig`); an unsigned bundle is never served there.

## [0.9.14] - 2026-10-24

### Fixed

- A mosh connection that fails right away (seen from the tablet after a machine woke from
  sleep) no longer loops on "reconnecting": the same terminal opens over plain ssh.

## [0.9.13] - 2026-10-24

### Fixed

- A machine that could not be reached for a moment (a Mac waking from sleep, a phone
  changing networks) no longer closes the terminal pane of the workspace: it keeps
  reconnecting, and a missing pane is made again. Before, every tap then failed with
  "no workspace window".
- Back online, the workspace shows again the terminal it was showing before.
- A device added after the workspace was built gets its tab on its own (within a minute,
  or when dm is opened again); no restart needed.
- A device just enrolled fetches the panel on its first "dm" (the join line leaves the
  binary out), so it shows the same layout as every other device instead of the old panel.

## [0.9.12] - 2026-10-24

### Changed

- Each terminal of the list is three lines tall (its name between two padding lines with
  the same background), a comfortable touch target; a tap anywhere on it opens it.
- A list longer than the screen shows a scrollbar and scrolls one terminal per wheel step
  or swipe, on its own: the terminal on the right keeps its position (it scrolls its own
  history).

## [0.9.11] - 2026-10-23

### Changed

- The status bar is three lines tall: machine tabs and Exit (and the list toggle on
  phones) are large touch targets on tablet, phone and desktop alike.
- The terminal list remembers its last reading per machine: a new workspace draws the
  list and opens the last terminal at once instead of "Loadingâ¦" while the machine
  answers. The language catalog is cached the same way.

### Fixed

- The workspace jumped on its first frames: it was built at 160x45 and laid out for the
  real screen only after attaching. It is now built at the size of the terminal and laid
  out before it is shown.
- Two tests meant to load the layout in a real tmux were running against the stub.

## [0.9.10] - 2026-10-23

### Changed

- The list buttons are larger touch targets: three lines tall with a background, the
  label centered, filling the list width, and an empty line before the terminals. Exit
  and the narrow-screen buttons in the status bar get wider padding.

## [0.9.9] - 2026-10-23

### Changed

- "+ New" and "Delete" moved from the status bar to the top of the terminal list, like the
  VS Code terminal panel (keys `n`/`+` and `x`/`Delete` in the list). The status bar keeps
  only Exit (and the list toggle on narrow screens).

### Fixed

- The workspace could flicker on Android: every size report re-applied the list width,
  and each resize redraws the whole window. The list is now resized only when its width
  changed.

## [0.9.8] - 2026-10-23

### Fixed

- Accents and symbols showed as "_" in remote terminals (e.g. "_Hola! _En qu_"): over ssh
  the locale does not arrive and tmux fell back to ASCII. Every attach now forces UTF-8
  (`tmux -u`).
- The workspace could stay wider than the screen that opened it (buttons cut on a tablet).
  It now always takes the size of the screen looking at it.
- A new remote terminal never got its origin/creation metadata (`set-option` does not take
  the `=name` form).

## [0.9.7] - 2026-10-23

### Fixed

- A device without any tmux session yet (a phone, a fresh machine) showed as "offline":
  `dm _who` failed under pipefail when tmux had no server. It now reports no terminals,
  and the panel offers "+" to create the first one.

## [0.9.6] - 2026-10-23

### Fixed

- After `dm update`, `dm` re-attached the workspace built by the previous version, whose
  list was still the old program in memory (on Termux: "fork/exec â¦"). The workspace is now
  stamped with the dm version and rebuilt when it changes.
- The Termux extra-keys notice is shown once, not on every `dm update`.

## [0.9.5] - 2026-10-23

### Added

- A tab for this device (â), first: its own terminals, reached locally (no ssh, no hub).
  On a phone it lists the local tmux sessions; on a machine it replaces the trip through
  the hub to itself.

### Fixed

- Termux: the panel's list stayed on "loadingâ¦" with "fork/exec â¦": Go programs bypass
  termux-exec, so dm's "#!/usr/bin/env bash" could not run. dm now passes its bash
  (`DM_BASH`) and the panel runs dm through it.
- A machine check could fail under pipefail (`| grep -q` and SIGPIPE).

### Changed

- Buttons with words in the user's language (New / Delete / Exit, Nueva / Borrar / Salir);
  phones get symbols (â° + â â) since Termux has no emoji font.

## [0.9.4] - 2026-10-23

### Changed

- Terminal list closer to VS Code: the `>_` icon takes the machine color and the running
  program follows the name in gray (`api  claude`); the active machine tab is underlined;
  the `+ ð â â°` buttons are wider for touch.

## [0.9.3] - 2026-10-23

### Fixed

- `dm` re-attached a workspace left by an older version (tabs per terminal, card panel)
  instead of opening the VS Code like layout. An old workspace is now replaced; it only
  holds views, the terminals on the machines are kept.
- `dm` typed inside a remote terminal opened a panel inside the panel (and so on). It now
  refuses when another device is looking at that terminal, and in a local tmux (machines
  start every terminal in tmux) it hands the window over to the panel instead of nesting.

## [0.9.2] - 2026-10-23

### Changed

- `dm` now opens a VS Code like terminal panel on tmux (3.2+): the status bar is the machine
  selector, each machine window has the list of its terminals on the left (`dm-tui sidebar`) and
  the real remote terminal on the right; status buttons `+` new, `delete` and `exit`, a `â°`
  button on phones (under 70 columns the terminal fills the screen). The card panel stays with
  `DM_UI=cards` and the fzf panel with `DM_UI=fzf`; both are also the automatic fallback without
  `dm-tui` or with tmux older than 3.2.

### Added

- `dm _ws <sub>` workspace commands (validated, used by the layout) and `dm _feed HOST`.
- `DM_DEMO=1` demo hook and `DM_WS_SOCKET` to run a second workspace (screenshots, tests).

## [0.9.1] - 2026-10-23

### Added

- Hub: optional `HUB_OPEN_PORTS` in `hub.conf` (`8730 9000/udp`) opens services running on
  the hub to the mesh only (chain `DEVMESH-HUB-IN`). Re-apply with `devmesh-fw up devmesh`.

## [0.9.0] - 2026-10-22

### Added

- `dm vscode on|off|status` (machines): a `devmesh` terminal profile in VS Code, Insiders and
  Cursor, so their terminals start inside tmux and other devices can attach to them. `on`
  backs up `settings.json` once, keeps your previous default terminal and refuses to edit
  files with comments (it prints the snippet instead).
- `dm _vscode-shell`: the shell that profile runs; the tmux session is named after the folder.
- New panel, `dm-tui` (Go, Bubble Tea), built for touch on a portrait tablet or a phone:
  every machine is a section and every terminal a card with its agent state, origin,
  clients, last activity and a live thumbnail of its screen. One column on a phone, two on
  a portrait tablet, more on wide screens, plus a detail pane from 140 columns (full screen
  detail on narrow ones). Machines refresh every 4 s and the thumbnails of the visible
  cards every 3 s, never blocking the keyboard. Tappable cards and buttons, wheel scroll,
  filter (`/`), guided new terminal, add device, devices list, shortcuts, and a friendly
  first-run screen. It only draws: every remote operation still goes through the bash `dm`.
- `dm _feed`, `_shot`, `_proj`, `_i18n` and `_new` (machine-readable feed, thumbnails,
  projects, the active translation catalog and the validated "new terminal") that the panel
  relies on. `dm` starts `dm-tui` when there is a binary for the OS/arch (`bin/dm-tui-<os>-<arch>`
  in the share directory, or `dm-tui` in PATH; Termux is android/arm64) and `DM_TUI` is not
  `0`; otherwise it keeps using the fzf panel.
- `make tui`, `make tui-all` (macOS, Linux and Android/Termux, arm64 and amd64),
  `make tui-check`; `make hub` builds them so the signed client bundle carries them, and
  the release tarball includes them. CI has a new `go` job (vet, gofmt, tests, builds).
- Repository hygiene: no tracked symlink may point outside the repository; `.claude/` is ignored.

### Changed

- On the home screen of the new panel `esc` clears the filter and then quits (it used to do
  nothing without a filter).
- Enrollment scripts leave the `dm-tui` binaries out (they are several MB each); `dm update`
  installs the one for the device.

## [0.8.1] - 2026-10-22

### Fixed

- Termux: the 0.8.0 `ControlPath` (`~/.ssh/devmesh-%n-%C`) exceeded the Unix socket
  path limit under Termux's long home, so every ssh to the hub failed ("too long for Unix
  domain socket") and `dm update` could not run. It is now `~/.ssh/dm-%n`; the 0.8.0
  value is still accepted. Stuck devices: replace the ControlPath line in
  `~/.ssh/config.d/devmesh` with `ControlPath ~/.ssh/dm-%n`, then `dm update`.

## [0.8.0] - 2026-10-22

### Added

- Mesh firewall on Linux machines (`devmesh-node-fw`, run as `PostUp`/`PostDown` of the
  WireGuard interface): the mesh reaches only SSH, mosh and ping by default. Open ports on
  purpose with `sudo devmesh-node mesh open|close <tcp|udp>/<port>`; `devmesh-node mesh status`
  and `dm mesh` show the state. `dm update` installs it on existing machines. Without
  `iptables` the machine is left as before, with a warning.
- Hub: from the mesh only ping and SSH on 2222 are accepted, and Docker published
  containers are not reachable through the mesh address (`DOCKER-USER` drop).
- Signed trust: device keys, machine host keys and client bundles are signed
  by approver devices (`ssh-keygen -Y`). New devices stay pending until
  `dm approve` (fingerprint tails typed from the new device). Signed
  revocations with a monotonic epoch (`dm rm` on an approver). Commands:
  `dm approve`, `dm trust init|pin|status`, `devmesh invite <name> --owner`.
- `docs/SECURITY-MODEL.md`: assets, attackers, guarantees and residual risks.
- Hub without a domain: IP mode with a self-signed certificate on its own
  port (8443) and a pinned public key in the join line; `dm repoint` after
  moving an IP-mode hub.
- Hub in Docker (`docker/hub/`), and a guided installer (`install.sh`) that
  verifies the release checksums.
- `dm watch`: notifications when an agent waits for approval, with Approve,
  Reject and Open buttons on Android (Termux:API).
- English user interface by default, Spanish with `DM_LANG=es` or `LANG=es_*`.
- Termux extra-keys row (Esc, Ctrl, Tab, arrows) when the user has none.
- CI (lint, unit on Linux and macOS, integration, Docker image) and releases
  with SHA256SUMS and build provenance; demo GIF (`make demo`).
- MIT license, security policy, contributing guide, issue templates,
  repository hygiene tests.

### Changed

- Services listening on `0.0.0.0` on a machine (dev servers, databases) are no longer
  reachable from other devices or from the hub unless opened. Use `dm port`, or
  `sudo devmesh-node mesh open`.
- `node.conf` gains the optional `DM_MESH_OPEN`, kept across re-runs of the join line.
- The hub's ssh_config is validated against the exact grammar devmesh renders
  before it is installed (no command-running options, every alias pinned to
  its own host key); the device list is validated field by field.
- `ControlPath` is now `~/.ssh/devmesh-%n-%C` (one shared connection per alias).
- Documentation: `README.md` and `docs/en/GUIDE.md` in English,
  `docs/es/GUIA.md` in Spanish, design history in `docs/history/DESIGN.md`.

### Fixed

- `dm _who` on Debian/Ubuntu (mawk) listed attached devices with a leading
  comma; awk regexes no longer use `{m,n}` intervals.
- `dm repoint` updates the root-owned WireGuard config and the node's
  known_hosts.

### Removed

- Personal deployment data from tracked files.

## [0.6.1] - 2026-10-21

### Added

- Live single-screen panel: machine cards, terminal list with agent state,
  and a live preview of the selected terminal.

### Changed

- SSH connections are shared between commands on the same host.
- The `dm port` command opens its own connection instead of reusing the
  terminal connection.

### Fixed

- Project-name filtering in the panel.
