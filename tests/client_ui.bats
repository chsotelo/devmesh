#!/usr/bin/env bats
# dm _ui: the non-interactive interface of the web panel (rows of tab-separated fields), and
# dm ui, which starts the panel's server.

load helpers

setup() {
  setup_client
  dm_platform() { printf 'linux\n'; }
  # Defined by client/bin/dm, which these unit tests do not run.
  dm_share_dir() { printf '%s\n' "$DM_SHARE"; }
  T=$'\t'
}

# An approver device: its own key is the only allowed signer.
make_approver() {
  ssh-keygen -q -t ed25519 -N '' -C test -f "$HOME/.ssh/id_devmesh"
  export DM_ALLOWED_SIGNERS="$BATS_TEST_TMPDIR/allowed_signers"
  tr_allowed_line tablet "$(dm_trust_my_pub)" >"$DM_ALLOWED_SIGNERS"
}

@test "_ui rows: control characters in a field never add a row or a column" {
  run dm_ui_row note "a${T}b"$'\n'"c" ""
  [ "$status" -eq 0 ]
  [ "$output" = "note${T}a b c${T}-" ]
}

@test "_ui self: one row with the identity of this device" {
  run dm_ui_api self
  [ "$status" -eq 0 ]
  [[ $output == "self${T}tablet${T}phone${T}-${T}linux${T}"*"${T}open${T}0${T}hub.example.test${T}"* ]]
}

@test "_ui devices: one row per device, without the tunnel port" {
  run dm_ui_api devices
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "device${T}lap${T}machine${T}10.73.0.2${T}22${T}dev${T}home${T}aa:bb:cc:dd:ee:01" ]
  [ "${#lines[@]}" -eq 3 ]
}

@test "_ui status: an online machine reports its path; a phone has none" {
  ssh_reply lap "dm _power_do caps" "suspend=yes off=yes wol=na"
  ssh_reply lap "cat /run/devmesh/lan" "192.168.1.10 192.168.1.0/24 eth0"
  ssh_reply pc2 "cat /run/devmesh/lan" "192.168.1.11 192.168.1.0/24 eth0"
  run dm_ui_api status lap
  [ "$status" -eq 0 ]
  [ "$output" = "status${T}lap${T}mesh${T}1${T}1${T}0${T}ok${T}-" ]
  run dm_ui_api status tablet
  [ "$output" = "status${T}tablet${T}self${T}0${T}0${T}0${T}unsupported${T}-" ]
}

@test "_ui status: an offline machine with a relay on its LAN can be woken" {
  export STUB_SSH_DOWN="lap lap-b"
  run dm_ui_api status lap
  [ "$status" -eq 0 ]
  [ "$output" = "status${T}lap${T}offline${T}0${T}0${T}1${T}ok${T}-" ]
}

@test "_ui status: when nothing can be done the row says why, in words" {
  export STUB_SSH_DOWN="pc2 pc2-b"
  run dm_ui_api status pc2
  [ "$status" -eq 0 ]
  [[ $output == "status${T}pc2${T}offline${T}0${T}0${T}0${T}no-mac${T}"*"MAC"* ]]
}

@test "_ui: device names and actions are validated before anything runs" {
  run dm_ui_api status 'lap;id'
  [ "$status" -ne 0 ]
  run dm_ui_api status ghost
  [ "$status" -ne 0 ]
  [[ $output == *"no device 'ghost'"* ]]
  run dm_ui_api power lap reboot
  [ "$status" -ne 0 ]
  run dm_ui_api power tablet suspend
  [ "$status" -ne 0 ]
  [[ $output == *"is not a machine"* ]]
  run dm_ui_api nope
  [ "$status" -ne 0 ]
  ! grep -q 'ssh .*_power_do suspend' "$STUB_LOG"
}

@test "_ui ports: only numeric ports are listed" {
  ssh_reply lap "dm _ports" "3000${T}node"$'\n'"x;y${T}evil"$'\n'"5432${T}postgres"$'\n'
  run dm_ui_api ports lap
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "port${T}3000${T}node" ]
  [ "${lines[1]}" = "port${T}5432${T}postgres" ]
  [ "${#lines[@]}" -eq 2 ]
}

@test "_ui forwards: lists the forwards dm started and stops one by its local port" {
  sleep 60 &
  local pid=$!
  export STUB_PS="$BATS_TEST_TMPDIR/ps"
  {
    printf '%s ssh -f -N -o ControlMaster=no -L 127.0.0.1:13000:127.0.0.1:3000 lap-b\n' "$pid"
    printf '999999 ssh -N -L 0.0.0.0:80:10.0.0.1:80 other\n'
    printf '999998 vim notes\n'
  } >"$STUB_PS"
  run dm_ui_api forwards
  [ "$status" -eq 0 ]
  [ "$output" = "forward${T}13000${T}3000${T}lap" ]
  run dm_ui_api forward-stop 3000
  [ "$status" -ne 0 ]
  kill -0 "$pid"
  run dm_ui_api forward-stop 13000
  [ "$status" -eq 0 ]
  ! kill -0 "$pid" 2>/dev/null
}

@test "_ui forward: starts a forward and prints the local port" {
  run dm_ui_api forward lap 3000
  [ "$status" -eq 0 ]
  [ "$output" = "forward${T}3000${T}3000${T}lap" ]
  grep -q -- '-L 127.0.0.1:3000:127.0.0.1:3000 lap' "$STUB_LOG"
  run dm_ui_api forward lap 70000
  [ "$status" -ne 0 ]
  run dm_ui_api forward lap '80;id'
  [ "$status" -ne 0 ]
}

@test "_ui mesh: the firewall rules of a Linux machine, read only" {
  DM_MESH_OPEN="tcp/8000" DM_LAN_TRUST="192.168.1.0/24@aa:bb:cc:dd:ee:ff" run dm_ui_api mesh
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "mesh${T}1${T}off" ]
  [[ $output == *"open${T}tcp/8000${T}extra"* ]]
  [[ $output == *"lan${T}192.168.1.0/24${T}aa:bb:cc:dd:ee:ff"* ]]
  printf 'on\n' >"$BATS_TEST_TMPDIR/mesh-fw"
  DM_RUN=$BATS_TEST_TMPDIR run dm_ui_api mesh
  [ "${lines[0]}" = "mesh${T}1${T}on" ]
  dm_platform() { printf 'macos\n'; }
  run dm_ui_api mesh
  [ "$output" = "mesh${T}0" ]
}

@test "_ui pending: devices waiting for approval, never their keys" {
  local c h
  c=$(new_ssh_pub "$BATS_TEST_TMPDIR/c")
  h=$(new_ssh_pub "$BATS_TEST_TMPDIR/h")
  ssh_reply hub-admin "pending" "desk${T}machine${T}$c${T}$h${T}2026-01-02${T}10.0.0.9${T}client+host"$'\n'
  run dm_ui_api pending
  [ "$status" -eq 0 ]
  [ "$output" = "pending${T}desk${T}machine${T}2026-01-02${T}10.0.0.9${T}client+host" ]
  [[ $output != *ssh-ed25519* ]]
}

@test "_ui approve: signs only when the fingerprint tails typed on stdin match" {
  make_approver
  local c tail
  c=$(new_ssh_pub "$BATS_TEST_TMPDIR/c")
  tail=$(dm_fp_tail "$c")
  ssh_reply hub-admin "pending" "fon${T}phone${T}$c${T}-${T}2026-01-02${T}10.0.0.9${T}client"$'\n'
  run dm_ui_api approve fon <<<"0000000000000000"
  [ "$status" -ne 0 ]
  [[ $output == *"does not match"* ]]
  ! grep -q 'hub-admin approve fon' "$STUB_LOG"
  run dm_ui_api approve fon <<<"$tail"
  [ "$status" -eq 0 ]
  [[ $output == *"ok${T}approve${T}fon"* ]]
  grep -q 'hub-admin approve fon' "$STUB_LOG"
}

@test "_ui approve: refused on a device that is not an approver" {
  run dm_ui_api approve fon <<<"0000000000000000"
  [ "$status" -ne 0 ]
  [[ $output == *"not an approver"* ]]
}

@test "_ui trust: mode, this device's fingerprint and its approvers" {
  make_approver
  run dm_ui_api trust
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "mode${T}signed" ]
  [[ $output == *"fp${T}client${T}SHA256:"* ]]
  [[ $output == *"approver${T}tablet${T}SHA256:"* ]]
  [[ $output == *"me${T}1"* ]]
  [[ $output == *"waiting${T}0"* ]]
}

@test "_ui invite: the join line and the hub's note, with validated arguments" {
  ssh_reply hub-admin "invite desk --lan home" "Invite for desk, valid 15 min"$'\n'"JOIN: curl -fsS https://hub.example.test/j/abc | bash"$'\n'
  run dm_ui_api invite desk home
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "join${T}curl -fsS https://hub.example.test/j/abc | bash" ]
  [ "${lines[1]}" = "note${T}Invite for desk, valid 15 min" ]
  run dm_ui_api invite 'Desk 1'
  [ "$status" -ne 0 ]
  run dm_ui_api invite desk 'my lan'
  [ "$status" -ne 0 ]
}

@test "_ui remove: never this device, never an unknown one" {
  run dm_ui_api remove tablet
  [ "$status" -ne 0 ]
  [[ $output == *"the device you are on"* ]]
  run dm_ui_api remove ghost
  [ "$status" -ne 0 ]
  ! grep -q 'hub-admin remove' "$STUB_LOG"
  run dm_ui_api remove pc2
  [ "$status" -eq 0 ]
  grep -q 'hub-admin remove pc2 --confirm pc2' "$STUB_LOG"
}

@test "_ui doors: a machine sees every phone's door, tried only through a known alias" {
  DM_KIND=machine run dm_ui_api doors
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "doors${T}visitor${T}0${T}-" ]
  [ "${lines[1]}" = "door${T}tablet${T}unavailable${T}0${T}-" ]
  ! grep -q 'tablet-door' "$STUB_LOG"
  mkdir -p "$HOME/.ssh/config.d"
  printf 'Host tablet-door\n  HostName 10.73.0.4\n' >"$HOME/.ssh/config.d/devmesh-door"
  run dm_ui_api doors
  [ "${lines[1]}" = "door${T}tablet${T}open${T}0${T}-" ]
  STUB_SSH_DOWN=tablet-door run dm_ui_api doors
  [ "${lines[1]}" = "door${T}tablet${T}closed${T}0${T}-" ]
}

@test "_ui doors: a phone in open mode cannot open its door, and says why" {
  DM_DOOR_ANY_PLATFORM=1 run dm_ui_api doors
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "doors${T}host${T}0${T}open-mode" ]
  [ "${lines[1]}" = "door${T}tablet${T}closed${T}0${T}-" ]
  DM_DOOR_ANY_PLATFORM=1 run dm_ui_api door-open 12h
  [ "$status" -ne 0 ]
}

@test "dm ui: says how to get the panel when it is not installed" {
  # A share directory with no panel next to it (a checkout may have ui/bin/dm-ui built).
  dm_share_dir() { printf '%s\n' "$BATS_TEST_TMPDIR/share"; }
  DM_UI_BIN="" run dm_ui
  [ "$status" -ne 0 ]
  [[ $output == *"not installed"* ]]
}

@test "dm ui: runs the panel's server with the path of this dm" {
  local bin="$BATS_TEST_TMPDIR/dm-ui"
  printf '#!/bin/sh\necho "dm=$DM_UI_DM args=$*"\n' >"$bin"
  chmod +x "$bin"
  DM_SELF=/opt/dm DM_UI_BIN="$bin" run dm_ui link
  [ "$status" -eq 0 ]
  [ "$output" = "dm=/opt/dm args=link" ]
}

@test "install: the bundle's panel binary for this platform is installed, a stale one removed" {
  # shellcheck source=/dev/null
  source "$REPO/client/lib/bootstrap_common.sh"
  local share="$BATS_TEST_TMPDIR/share" target
  target=$(bs_ui_target)
  export DM_DIST_DIR="$BATS_TEST_TMPDIR/dist"
  mkdir -p "$DM_DIST_DIR/libexec" "$share/libexec"
  printf 'old\n' >"$share/libexec/dm-ui"
  # A bundle without the panel: the old binary must not stay behind.
  bs_install_ui "$share"
  [ ! -e "$share/libexec" ]
  printf 'mine\n' >"$DM_DIST_DIR/libexec/dm-ui-$target"
  printf 'other\n' >"$DM_DIST_DIR/libexec/dm-ui-plan9-mips"
  bs_install_ui "$share"
  [ "$(cat "$share/libexec/dm-ui")" = mine ]
  [ -x "$share/libexec/dm-ui" ]
  [ "$(ls "$share/libexec")" = dm-ui ]
}

@test "install: the panel's platform name follows the device" {
  # shellcheck source=/dev/null
  source "$REPO/client/lib/bootstrap_common.sh"
  uname() { if [[ $1 == -m ]]; then printf 'aarch64\n'; else printf 'Linux\n'; fi; }
  [ "$(TERMUX_VERSION=1 bs_ui_target)" = android-arm64 ]
  [ "$(TERMUX_VERSION='' PREFIX=/usr bs_ui_target)" = linux-arm64 ]
  uname() { if [[ $1 == -m ]]; then printf 'arm64\n'; else printf 'Darwin\n'; fi; }
  [ "$(TERMUX_VERSION='' PREFIX=/usr bs_ui_target)" = darwin-arm64 ]
  uname() { printf 'riscv64\n'; }
  run bs_ui_target
  [ "$status" -ne 0 ]
}

@test "service: the systemd unit runs the panel in the foreground, only for a devmesh user" {
  local unit="$REPO/client/systemd-user/devmesh-ui.service"
  grep -qx 'ExecStart=/usr/local/bin/dm ui serve --no-open' "$unit"
  grep -qx 'ConditionPathExists=/usr/local/share/devmesh/libexec/dm-ui' "$unit"
  grep -qx 'ConditionPathExists=%h/.ssh/id_devmesh' "$unit"
  grep -qx 'WantedBy=default.target' "$unit"
}

@test "service: a Termux shell starts the panel in the background; other shells do not" {
  local bin="$BATS_TEST_TMPDIR/bin"
  mkdir -p "$bin"
  printf '#!/bin/sh\necho "dm $*" >>"%s/calls"\n' "$BATS_TEST_TMPDIR" >"$bin/dm"
  chmod +x "$bin/dm"
  PATH="$bin:$PATH" TERMUX_VERSION="" bash -ic ". '$REPO/client/shell/devmesh.sh'; sleep 0.3" 2>/dev/null
  [ ! -e "$BATS_TEST_TMPDIR/calls" ]
  PATH="$bin:$PATH" TERMUX_VERSION=0.118 bash -ic ". '$REPO/client/shell/devmesh.sh'; sleep 0.5" 2>/dev/null
  [ "$(cat "$BATS_TEST_TMPDIR/calls")" = "dm ui start" ]
}

@test "service: a Termux install writes the boot script and restarts the panel" {
  local prefix="$BATS_TEST_TMPDIR/usr"
  mkdir -p "$prefix/bin" "$prefix/share/devmesh/libexec"
  printf '#!/bin/sh\necho "dm $*" >>"%s/calls"\n' "$BATS_TEST_TMPDIR" >"$prefix/bin/dm"
  chmod +x "$prefix/bin/dm"
  export DM_DIST_DIR="$REPO/client" PREFIX="$prefix"
  # shellcheck source=/dev/null
  source "$REPO/client/lib/bootstrap_termux.sh"
  # A bundle without the panel: nothing is started, an old boot script goes away.
  mkdir -p "$HOME/.termux/boot"
  : >"$HOME/.termux/boot/devmesh-ui"
  termux_ui_start
  [ ! -e "$HOME/.termux/boot/devmesh-ui" ]
  [ ! -e "$BATS_TEST_TMPDIR/calls" ]
  printf '#!/bin/sh\n' >"$prefix/share/devmesh/libexec/dm-ui"
  chmod +x "$prefix/share/devmesh/libexec/dm-ui"
  termux_ui_start
  [ -x "$HOME/.termux/boot/devmesh-ui" ]
  grep -qx "exec $prefix/bin/dm ui start" "$HOME/.termux/boot/devmesh-ui"
  [ "$(cat "$BATS_TEST_TMPDIR/calls")" = "dm ui stop"$'\n'"dm ui start" ]
}

@test "service: a Termux install makes Share > Termux open the panel, and keeps the user's own scripts" {
  local prefix="$BATS_TEST_TMPDIR/usr"
  mkdir -p "$prefix/bin" "$prefix/share/devmesh/libexec" "$HOME/bin"
  export DM_DIST_DIR="$REPO/client" PREFIX="$prefix"
  # shellcheck source=/dev/null
  source "$REPO/client/lib/bootstrap_termux.sh"
  printf '#!/bin/sh\necho mine\n' >"$HOME/bin/termux-url-opener"
  # Without the panel there is nothing to open.
  termux_share_hooks
  [ ! -e "$HOME/bin/termux-file-editor" ]
  printf '#!/bin/sh\n' >"$prefix/share/devmesh/libexec/dm-ui"
  chmod +x "$prefix/share/devmesh/libexec/dm-ui"
  termux_share_hooks
  [ -x "$HOME/bin/termux-file-editor" ]
  # Whatever another app shares is never an option, and shared text is never read as a file.
  grep -qx "exec $prefix/bin/dm share -- \"\$@\"" "$HOME/bin/termux-file-editor"
  [ "$(sed -n 2p "$HOME/bin/termux-url-opener")" = "echo mine" ]
  # Its own script is refreshed, and removed again when the panel goes away.
  termux_share_hooks
  rm "$prefix/share/devmesh/libexec/dm-ui"
  termux_share_hooks
  [ ! -e "$HOME/bin/termux-file-editor" ]
  [ -e "$HOME/bin/termux-url-opener" ]
  # Without a script of the user's, shared text opens the panel as text only.
  rm "$HOME/bin/termux-url-opener"
  printf '#!/bin/sh\n' >"$prefix/share/devmesh/libexec/dm-ui"
  chmod +x "$prefix/share/devmesh/libexec/dm-ui"
  termux_share_hooks
  grep -qx "exec $prefix/bin/dm share --text -- \"\$@\"" "$HOME/bin/termux-url-opener"
}

@test "_ui send: files go to the machine's inbox, and only real files of a known machine" {
  ssh_reply lap "dm _dest inbox" "/home/dev/devmesh-inbox"
  printf 'x' >"$BATS_TEST_TMPDIR/a.txt"
  ln -s "$BATS_TEST_TMPDIR/a.txt" "$BATS_TEST_TMPDIR/link.txt"
  dm_scp() { printf 'scp %s %s %s\n' "$@" >>"$STUB_LOG"; }
  run dm_ui_api send lap "$BATS_TEST_TMPDIR/a.txt"
  [ "$status" -eq 0 ]
  [ "$output" = "sent${T}lap${T}/home/dev/devmesh-inbox${T}1" ]
  grep -q "^scp lap $BATS_TEST_TMPDIR/a.txt @HOST@:/home/dev/devmesh-inbox/$" "$STUB_LOG"
  for bad in "$BATS_TEST_TMPDIR/link.txt" "$BATS_TEST_TMPDIR/nope" relative.txt "$BATS_TEST_TMPDIR"; do
    run dm_ui_api send lap "$bad"
    [ "$status" -ne 0 ]
  done
  run dm_ui_api send tablet "$BATS_TEST_TMPDIR/a.txt"
  [ "$status" -ne 0 ]
  run dm_ui_api send lap
  [ "$status" -ne 0 ]
}

@test "_ui update-check: what this device runs, what the hub offers, and who installs it" {
  mkdir -p "$BATS_TEST_TMPDIR/share"
  printf '1.2.3\n' >"$BATS_TEST_TMPDIR/share/VERSION"
  dm_share_dir() { printf '%s\n' "$BATS_TEST_TMPDIR/share"; }
  ssh_reply hub-admin version "99.0.0"$'\n'
  run dm_ui_api update-check
  [ "$output" = "update${T}1.2.3${T}99.0.0${T}1${T}system" ]
  dm_platform() { printf 'termux\n'; }
  run dm_ui_api update-check
  [[ $output == *"${T}1${T}manual" ]]
  make_approver
  DM_TRUST=signed run dm_ui_api update-check
  [[ $output == *"${T}1${T}auto" ]]
  DM_TRUST=signed DM_AUTO_UPDATE=0 run dm_ui_api update-check
  [[ $output == *"${T}1${T}manual" ]]
  ssh_reply hub-admin version "1.2.3"$'\n'
  run dm_ui_api update-check
  [[ $output == *"${T}0${T}"* ]]
  STUB_SSH_DOWN=hub-admin run dm_ui_api update-check
  [[ $output == "update${T}1.2.3${T}-${T}0${T}"* ]]
}

@test "door open --only: without a valid machine name nothing is opened, never the door for all" {
  dm_door_open() { printf '[%s] [%s]\n' "$1" "$2" >>"$BATS_TEST_TMPDIR/opened"; }
  for args in "20m --only" "--only" "20m --only Lap" "20m --only -x" "20m --only ../x" "--only --only"; do
    # shellcheck disable=SC2086 # the words of each case
    run dm_door open $args
    [ "$status" -ne 0 ] || {
      echo "opened with: $args"
      return 1
    }
  done
  run dm_door open 20m --only ""
  [ "$status" -ne 0 ]
  [ ! -e "$BATS_TEST_TMPDIR/opened" ]
  dm_door open 20m --only lap
  dm_door open --only lap
  dm_door open 2h
  [ "$(cat "$BATS_TEST_TMPDIR/opened")" = "[20m] [lap]"$'\n'"[30m] [lap]"$'\n'"[2h] []" ]
}

@test "_ui invite: the join line from the hub is never an option of qrencode" {
  grep -q 'qrencode -t SVG -m 2 -o - -- "$join"' "$REPO/client/lib/dm_ui.sh"
}
