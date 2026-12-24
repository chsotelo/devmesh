# devmesh security model

## Assets

- **Access to your machines**: who can open an SSH session on each machine.
- **Terminal contents**: what you type and see in the terminals on your machines (`dm go` sessions, Herdr terminals).
- **Keys**: each device's client key (`~/.ssh/id_devmesh`), machines' host keys, WireGuard keys, the hub's keys.
- **Client code** that `dm update` installs on every device.

## Mechanism

Approvers are devices of yours (the first one joins with `devmesh invite <name> --owner`). They sign with `ssh-keygen -Y sign`, namespace `devmesh`:

| Message | Meaning |
|---|---|
| `devmesh-client-v1 <name> <key>` | a device's client key may log in to machines |
| `devmesh-host-v1 <name> <key>` | a machine's SSH host key |
| `devmesh-signer-v1 <name> <key>` | a device is also an approver |
| `devmesh-bundle-v1 <version> <sha256>` | the client bundle for `dm update` |
| `devmesh-revoke-v1 <name> <key>` | a key is revoked |
| `devmesh-epoch-v1 <serial> <sha256>` | the revocation set at serial N |

An approver signs with a key of its own, `~/.ssh/id_devmesh_sign`, made by `dm trust rekey` on the
owner device: protected by a passphrase, asked on every approval, removal and release, and never
accepted as a login. The login key (`~/.ssh/id_devmesh`) has no passphrase, because programs use it
all day. Until `rekey` runs, the owner signs with its login key and `dm trust status` warns about
it. `rekey` signs everything again with the new key, replaces the login key too and revokes the old
one, so copies of it are worth nothing. Another approver (`dm approve --signer`) still signs with
its login key: prefer a single approver.

Each device verifies against its local `allowed_signers` (`ssh-keygen -Y verify`); the hub only stores and repeats signatures. Machines install only verified client keys (`devmesh-node`, every minute); `dm refresh` builds `known_hosts` only from signed host keys; `dm update` installs only a signed bundle that is not older than the installed one; unattended updates (`devmesh-node update` on machines every 30 minutes, `dm` on Macs and phones when it opens) run only in signed mode, with the same check, and the hub serves machines the signed bundle alone. Revocations are kept locally, so an old valid signature of a revoked key is never accepted again, and the signed epoch (serial + hash of the revocation set) makes a bundle that hides a revocation, or rolls back, get rejected. The hub's `ssh_config` and device list are unsigned but validated against the exact grammar the hub renders (no commands, aliases limited to known devices, trust options required).

## Attackers

| Attacker | Without approvers (0.7) | With approvers, devices in signed mode |
|---|---|---|
| Internet, no keys | Nothing: only 51820/udp, 2222/tcp and 443 or 8443/tcp are open; joining needs the code and its secret | Same |
| Stolen join line | Joins a device if used within 15 min (single use) | The device is **pending**: machines do not accept its key until an approver signs it, and the approver must type, for every key it signs, the last 16 characters of that key's fingerprint as printed on the new device: the client key, plus the host key for a machine (also for `--signer`). Until then it is a mesh peer that can only read (`ls`, `hosts`, `bundle`...) and remove itself: it cannot remove other devices, invite, or push notifications |
| Root on the hub | Adds a key and enters machines; impersonates machines; ships code to every device | Cannot add access, impersonate a machine or ship code. Can cut the service, see metadata (names, IPs, who connects and when), refuse to publish approvals or revocations, and attack devices that have not joined yet (see below) |
| Stolen phone or laptop | Enters machines until `dm rm` | Same until revoked. If it is an approver: revoke it from another approver (`dm rm`), which signs the revocation; machines drop the key and approver at the next sync |
| Compromised machine | Its login key opens **every machine that lets other machines in** (the default), as that machine's user. On the owner device that includes its files, but not its signing key without the passphrase | Same, except that a machine with `dm peers off` lets no other machine in. Run it at least on the owner device |

## Residual risks

- **Trust on first use at join.** The hub serves the join script, the first approver list and the current epoch. A hub compromised before a device joins can make that device trust the wrong approvers. Mitigation: at the end of the join the device prints its fingerprints; the approver types the last 16 characters of each key it signs (client, and host for machines), never shown by `dm approve`. `dm trust pin` asks for the last 16 characters of the owner's fingerprint read on the owner device (`dm trust status`): the root of trust is exactly that one confirmed key, and every other approver is accepted only through a valid signature chain from it (a second `owner` row is refused). Never copy these values from the hub.
- **Open mode.** Devices without `allowed_signers` (not pinned, `DM_TRUST` not `signed`) behave as in 0.7: the hub controls their keys, host keys and updates. `dm trust pin` ends this, one device at a time.
- **Metadata and availability.** The hub sees the topology and connection metadata and can drop service. Device names and IPs are not secret.
- **Revocation freshness.** A device learns about a revocation when it syncs a bundle carrying the new epoch. Until then, or while the hub withholds the new bundle entirely, it keeps trusting the key. Removing a machine revokes its host key as well as its client key, so its old host signature cannot be used under a name that was given again. A removed device that comes back needs new keys: the hub refuses the revoked ones and says which to delete. A device that has seen epoch N never accepts anything older, nor a serial more than 1000 ahead of the stored one.
- **Approver compromise.** An approver key can approve anything until it is revoked by another approver. Keep approvers few and locked. The passphrase protects the signing key against being copied; malware that stays on the owner device can still wait for the passphrase to be typed.
- **`dm peers off` and the hub.** Which devices are machines is known from their signed host keys. A compromised hub that hides a machine's host key makes that machine look like a phone, so its key would be accepted again; the hub alone still gains nothing by it.
- **Requirement.** Verifying devices need OpenSSH 8.1 or newer (`ssh-keygen -Y`): Ubuntu 20.04 and later, macOS 13 and later, current Termux.
- **Not protected.** The operating system of each machine, and what any program, agent or terminal runs there.

## Exposed ports (hub)

| Port | Why |
|---|---|
| 51820/udp | WireGuard (path A) |
| 2222/tcp | devmesh's own sshd: restricted accounts only (`enroll`, `dmadmin`, `tunnel`), keys only, no shell |
| 443/tcp (domain mode) or 8443/tcp (IP mode) | join scripts and ntfy |
| 80/tcp (domain mode, optional) | Let's Encrypt challenge |
| `HUB_OPEN_PORTS` (optional, from the mesh only) | services running on the hub itself that the owner opens on purpose, e.g. `HUB_OPEN_PORTS="8730 9000/udp"` in `hub.conf` (TCP by default, `port/udp` for UDP) |

From the mesh (interface `devmesh`) the hub accepts only established traffic, ping, 2222/tcp and
the ports listed in `HUB_OPEN_PORTS` (chain `DEVMESH-HUB-IN`; invalid entries are skipped with a
warning). Those rules apply to INPUT from the `devmesh` interface only, so an opened port is
reachable from the mesh and never from the internet. A service on the hub that has no encryption of
its own ends at the hub itself: nothing crosses the mesh decrypted beyond the WireGuard tunnel that
terminates there. Apply a change with `devmesh-fw up devmesh` (idempotent, the tunnel stays up).
The hub's `DOCKER-USER` rule, and Docker's `DOCKER-USER` drops what enters from the mesh and is
routed anywhere else, so containers published on the VPS are not reachable through `10.73.0.1`.
Without Docker the same drop is set in `FORWARD`: a device never reaches other networks of the hub.

Between devices the hub filters for those that cannot do it themselves (chain `DEVMESH-HUB-FWD`,
rebuilt when a device joins, is approved or is removed). A device waiting for approval reaches no
other device. A Mac, phone or tablet is reached only by ping, 22/tcp (Remote Login, where it is
on), 8022/tcp (its door) and the ports in `HUB_DEVICE_PORTS` of `hub.conf` (same format as
`HUB_OPEN_PORTS`). Linux machines filter for themselves. This filter lives on the hub, so root on
the hub can lift it.

## Exposed ports (machines)

| Where | Port | Why |
|---|---|---|
| Mesh, Linux machine | 22/tcp | sshd (listens on the devmesh IP and on `127.0.0.1`) |
| Trusted LAN, Linux machine | 22/tcp, 60000-61000/udp | only while the machine is on a LAN its owner trusted (`sudo devmesh-node lan trust`: subnet **and** router MAC, `DM_LAN_TRUST`). Then sshd also binds the LAN address and the chain `DEVMESH-LAN` accepts that subnet on that interface only. On any other network (a cafe using the same range has another router) sshd is not bound to the LAN at all and `DEVMESH-LAN` drops these ports outside the mesh and localhost. `devmesh-lan.timer` re-checks every minute |
| Mesh, Linux machine | 60000-61000/udp | mosh (path A) |
| Mesh, Linux machine | ping | diagnosis |
| Mesh, Linux machine | `DM_MESH_OPEN` | only what the owner opens with `sudo devmesh-node mesh open` |
| Mesh, any other port | n/a | dropped by the chain `DEVMESH-IN` on the machine (installed by `PostUp` of the WireGuard interface), so a service on `0.0.0.0` is not reachable by other devices or by the hub. Ports Docker publishes never reach `INPUT` (Docker DNATs them to the container): the chain `DEVMESH-FWD`, hooked from `DOCKER-USER`, applies the same allowlist to them |
| macOS, Android/Termux | n/a | no mesh firewall of their own (no `pf` / no root): the hub filters what reaches them (above); macOS sshd listens on `127.0.0.1` only |

The machine's firewall needs iptables, which the join installs when missing. If it is not in place,
`dm mesh` and the panel say so instead of listing the ports as filtered.

Path L (same LAN) changes where the connection goes, not what it trusts: the client only uses
an address the machine itself reported over path A/B while on a trusted LAN, private and
without leading zeros, with the same pinned host key (`HostKeyAlias`,
`StrictHostKeyChecking`). A stale address or a different host fails and `dm` falls back to the
hub. Fail-closed: the guarantee is sshd's bind, not only the firewall, so a flushed iptables
does not expose sshd on an untrusted network. Up to one minute after leaving a trusted LAN
for a network with the same subnet and the same address, sshd may still be bound there
(pubkey only) until the timer runs.

Traffic with no encryption of its own that crosses the mesh is decrypted at the hub (star
topology), so root on the hub can read it. SSH and `dm port` (inside SSH) are not readable.
Use `dm port` for web servers and databases instead of opening them.

## Herdr app keys and machine power

- **Herdr app keys (`dm herdr`).** `dm herdr allow <device> <ssh-public-key>` appends one line
  to `~/.ssh/authorized_keys` on every machine, tagged `devmesh-herdr:<device>`. The line is
  restricted with `from="<the device's mesh IP>"` and `no-agent-forwarding,no-port-forwarding,no-X11-forwarding`,
  so the key works only from that device's mesh address and cannot forward anything. It is
  a login separate from the device's devmesh client key: the approver signatures do not cover
  it, and the mesh address limits where it can be used, not who holds the private key.
  `dm herdr ls` lists the keys, `dm herdr revoke <device>` removes them, and `dm rm <device>`
  revokes them on every online machine (offline ones are reported; run the revoke again later).
  The address of a removed device is quarantined on the hub: it is handed out again only when no
  other address is free, so a line left on an offline machine does not match the next device.
- **macOS.** devmesh's own sshd on a Mac is localhost-only. For the Herdr app the owner turns
  on macOS Remote Login on purpose, which opens port 22 on the Mac's network interfaces:
  allow only your user, turn off full disk access for remote users, and make that sshd keys-only.
- **`dm use`** runs a command in a Herdr terminal on a machine over the same SSH access as
  `dm go`. It wakes the machine first with Wake-on-LAN when it is asleep. It needs herdr-core
  on the target; devmesh never installs it.
- **Power:** Linux nodes get `/etc/polkit-1/rules.d/50-devmesh-power.rules`, which lets the
  enrolled user (validated name) suspend and power off without a password; that is what a
  logged-in desktop user can already do locally. Wake-on-WLAN is enabled only on the WiFi
  connection of the machine's trusted LAN. `dm power` offers suspend or power off only when
  another online machine shares that LAN, so the machine can be woken again; `off` asks you
  to type the machine's name.

## Doors into phones (`dm door`)

Phones and tablets are clients: nothing listens on them. `dm door open` changes that for a
limited time and only for your machines:

- The sshd runs inside Termux, so Android's sandbox applies: it reaches Termux's own files and
  the shared storage the user granted (photos, Download, documents), never other apps' data.
- It listens only on the device's mesh address (port 8022). With the WireGuard tunnel off it
  cannot bind and does not start.
- `authorized_keys` holds only the client keys of machines whose host key and client key an
  approver signed, verified on the device from the signed bundle, each with
  `from="<machine mesh IP>",restrict`. The hub cannot add a key; a forged or reused signature is
  dropped. Pending devices, phones and tablets never get in.
- The door's host key is the device's own approver-signed client key. Machines pin it under the
  alias `devmesh-door-<device>` from the verified bundle, so there is no trust on first use.
- A timer closes it (1 minute to 4 hours, by the clock, started before sshd); `dm door close`
  closes it at once and ends every session it started. Closing removes the keys and config, and
  only signals processes whose command line is still the door's.
- A machine that enters gets a shell as the Termux user (rsync needs one). While the door is
  open it can read and change that shared storage and copy the device's own client key (it
  could then act as that device). The door therefore refuses to open on an approver device.
  Open it only while an agent works on it.

## Knocks (`dm knock`)

A machine can ask to be let into a phone: `dm knock <device> [time] [reason]`. The owner answers
on the device, and "yes" opens the door for that machine only (`dm door open --only`), or adds
it to a door that is already open without touching the sessions inside.

- The request is one line, `devmesh-knock-v1 <machine> <device> <time> <epoch> [reason]`,
  signed with the machine's own client key (`ssh-keygen -Y`, namespace `devmesh-knock`, so the
  signature is useless as an approval). The reason is at most 140 characters, no control ones.
- The hub is the mailbox: it stores the last knock of each machine per device for five minutes,
  lists it to that device only, and relays the answer. It accepts a knock only from an enrolled,
  approved machine, about itself, addressed to a phone. Its push notification names the two
  devices and nothing else, and is rate-limited per machine like the other pushes.
- The device shows a knock only when the signature verifies against the key the door would let
  in for that name: the machine's client key from the approver-signed bundle, for a machine
  whose host key is signed too. It also checks that the knock is addressed to it, that the time
  is a valid door time and that the request is less than ten minutes old. A hub that lies can
  hide a knock or replay a recent real one; it cannot make one up, change who asks, for how
  long or why.
- Accepting runs the door's own checks again (signed mode, not an approver device, verified
  bundle). Nothing is opened from what a page said: `dm` fetches and verifies the knock again.
- The panel keeps one request open with the hub while someone looks at it, so a knock shows up
  at once; a panel nobody looks at asks nothing.

## The web panel (`dm ui`)

The panel is a local server that runs `dm` for the user. It adds no access to the mesh: what it
can do is what that user can already do in a terminal. What it must not do is let anything
else (another user of the device, a web page open in the same browser, another device) act
through it.

- **Reach.** It listens on the loopback addresses only (`127.0.0.1`, and `::1` where the device
  has it); there is no option to listen elsewhere. It refuses to run as root. It is kept
  running as a service of the user (a systemd user unit, a launchd agent, or the Termux shell),
  never as a system service. Requests whose `Host` is not the loopback address, `localhost` or
  `devmesh.localhost`, with the panel's port, are refused, which stops a web page that resolves
  its own name to the loopback address (DNS rebinding). `devmesh.localhost` needs no
  configuration: names under `localhost` are reserved for the device itself (RFC 6761), so the
  friendly address adds no entry to a hosts file and announces nothing on the network.
- **Signing in.** There is no password. `dm ui` and `dm ui link` print a link with a token: an
  HMAC over an expiry and a nonce, made with a 32-byte secret in the panel's state directory
  (mode 0600, directory 0700). Reading that secret is what lets someone in, so the people who
  can open the panel are the people who can already run `dm` as that user. A link works once,
  for five minutes; ten bad attempts a minute are allowed. A panel running as a service prints
  no link, so none ends up in a log.
- **Sessions.** A random 256-bit id in an `HttpOnly`, `SameSite=Lax` cookie; only its SHA-256
  is stored. Lax and not Strict, because the panel is opened from outside itself all the time
  (the link `dm ui` hands to the browser, a shortcut), and with Strict those visits arrive
  without the cookie; a visit only reads a page, and no change relies on `SameSite` (below). A year at most, 90 days without use: the panel is always on and signing in again
  means going to a terminal, so sessions are long and ended on purpose (`Lock this browser`,
  `Sign out everywhere`).
- **The cookie alone is not a session.** Browsers send a cookie to every port of the host it
  was set for, so any program listening on another loopback port (another app on a phone,
  another user of a computer) can make the browser visit it and hand the cookie over. A session
  is therefore the cookie and a key: an HMAC of the session id, handed to the browser once, on
  the page that redeems the sign-in link, and kept in the browser's storage for the panel's
  exact origin (port included), which no other origin can read. The panel's scripts send it in
  `X-DM-Key` with every fragment and every change; it is never written into a page. With the
  cookie alone a program gets the page frames (names and addresses of the devices, which the
  page shows) and nothing else: no fragment, no change, no file sent.
- **Changes.** Every change is a `POST` that must come from one of the panel's own pages: an
  `Origin` equal to the panel's exact address, `Sec-Fetch-Site: same-origin` when the browser
  sends it, a JSON content type (which a cross-origin form cannot send), and the session's key.
  Another local web app, on another port, fails all of them.
- **Reading pages.** A page is refused only when another site loads it into something of its
  own (a frame, a script, an image), which `Sec-Fetch-Dest` tells; frames are also forbidden
  by `frame-ancestors 'none'`. Any other visit is served to a signed-in browser: browsers start
  visits in many ways they call cross-site (a link from the terminal, an installed app), and
  another site can never read the answer. Every refusal is logged in `panel.log`.
- **What the page may load.** `Content-Security-Policy: default-src 'none'` with only the
  panel's own scripts, styles and images; no inline code or styles exist (a test enforces it),
  no frames, no form targets elsewhere. Text from the hub or from machines reaches the page
  only through `html/template`, which escapes it, after the shell client and the server have
  each checked its shape.
- **Running `dm`.** Only `dm _ui <verb>` with arguments that passed validation, never through a
  shell, with a timeout and a cap on output. `dm _ui` validates again and prints no key.
- **What cannot be undone.** Powering off and removing a device require the device's name,
  checked by the server. Approving requires the fingerprint tails, which the panel passes to
  `dm approve` on stdin; the expected values are never sent to the browser, and nothing is
  signed unless they match. The panel refuses to remove the device it runs on.
- **Files on their way out.** What another app shares with the panel (it is a share target)
  or what its Send page uploads is first kept in `outbox/` in the state directory (mode 0700,
  names reduced to plain file names, at most 2 GB and 50 files, deleted after two hours).
  `POST /share` is accepted only from a signed-in browser as its own navigation: the share
  sheet's (which belongs to no site) or the panel's own form with the session's key. Another
  site's form is refused, and the browser would not send the session cookie with it. Nothing
  leaves the device there; sending is a separate action that needs the key and names the
  machine. Android's `Share > Termux` hands what is shared to `dm share --` (files) or
  `dm share --text --` (text): it is never an option, and a text that names a file on the
  device is sent as text, never as that file.
- **Updates.** On phones and Macs the panel starts `dm update` when the hub offers a newer
  client, only in signed mode, where `dm update` verifies the bundle against the device's
  approvers before installing. The panel downloads and verifies nothing itself.
- **Record.** Every change that passes the checks above, done or refused, is appended to
  `audit.log` in the state directory.
- **Residual risk.** The panel is plain HTTP on the loopback address: another process of the
  same user, or root, can read the traffic and the secret, as it can read the user's devmesh
  key. A browser extension with access to the page can act as the user. On a phone, any app
  can connect to the loopback address: without the session's key it gets the sign-in page or
  a page frame and nothing else. A program that holds the panel's port while the panel is not
  running (Android stops Termux at times) is, to the browser, the panel itself: it can read the
  key from the browser's storage when the user opens the panel. Plain HTTP on a fixed loopback
  port cannot prove which program answers. The panel refuses to start when another program
  holds its IPv6 address, which the friendly name may lead to first. On a shared device, lock
  the panel (`Settings → Lock this browser`) or stop it (`dm ui stop`) when you are done.

## Trust dependencies

OpenSSH (signatures, sshd), WireGuard, nginx, ntfy, curl, tmux (for `dm go`); in domain mode, Let's Encrypt; for backups, age. A flaw in any of these is outside what the signatures cover.
