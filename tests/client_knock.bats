#!/usr/bin/env bats
# dm knock: a machine asks to be let into a phone; the phone shows only knocks whose signature
# checks out, and "yes" opens its door for that machine alone.

load helpers

setup() {
  setup_hub
  setup_client
  # shellcheck source=/dev/null
  source "$REPO/client/lib/bootstrap_common.sh"
  K=$BATS_TEST_TMPDIR/keys
  mkdir -p "$K"
  export DM_TEST=1
  NOW=$(date +%s)
}

teardown() {
  local d f
  d=$(dirname "$DM_CONF")/door
  for f in "$d/sshd.pid" "$d/timer.pid"; do
    if [[ -r $f ]]; then
      pkill -P "$(cat "$f")" 2>/dev/null || true
      kill "$(cat "$f")" 2>/dev/null || true
    fi
  done
}

pubof() { awk '{print $1 " " $2}' "$1.pub"; }
owner_sign() { tr_sign "$HOME/.ssh/id_devmesh" "$(tr_msg "$1" "$2" "$3")"; }
admin() { SSH_ORIGINAL_COMMAND=$1 devmesh _ssh "${2:-tablet}"; }

enroll_dev() {
  local name=$1 kind=$2 code
  devmesh invite "$name" $([[ $kind == phone ]] && echo --phone) >/dev/null
  code=$(invite_code)
  {
    printf 'kind %s\nwg %s\n' "$kind" "$(new_wg_pub)"
    printf 'client %s\n' "$(new_ssh_pub "$K/$name-client")"
    if [[ $kind == machine ]]; then
      printf 'tunnel %s\nhost %s\nuser dev\n' "$(new_ssh_pub "$K/$name-tunnel")" "$(new_ssh_pub "$K/$name-host")"
    fi
  } | devmesh _enroll "$code" >/dev/null
}

approve_machine() {
  admin "approve $1" <<<"client $(owner_sign client "$1" "$(pubof "$K/$1-client")")"$'\n'"host $(owner_sign host "$1" "$(pubof "$K/$1-host")")" >/dev/null
}

# tablet: the owner (an approver) · lap, desk: approved machines · pc2: a machine still pending
# · fon: an approved phone, the one whose door is knocked on.
mesh() {
  local code t=$'\t'
  export STUB_ADMIN_CMD="bash '$REPO/server/sbin/devmesh' _ssh tablet"
  devmesh invite tablet --phone --owner >/dev/null
  code=$(invite_code)
  printf 'kind phone\nwg %s\nclient %s\n' "$(new_wg_pub)" "$(new_ssh_pub "$HOME/.ssh/id_devmesh")" |
    devmesh _enroll "$code" >/dev/null
  DM_NAME=tablet DM_OWNER=1 bs_trust_setup "$(dm_allowed_signers)" "$HOME/.ssh/id_devmesh.pub"
  printf 'DM_TRUST=signed\nDM_IP=10.73.0.4\n' >>"$DM_CONF"
  DM_TRUST=signed DM_IP=10.73.0.4
  enroll_dev lap machine
  enroll_dev pc2 machine
  enroll_dev fon phone
  enroll_dev desk machine
  approve_machine lap
  approve_machine desk
  admin "approve fon" <<<"client $(owner_sign client fon "$(pubof "$K/fon-client")")" >/dev/null
  ssh_reply hub-admin ssh-config "$(min_cfg)"
  ssh_reply hub-admin known-hosts "hub.example.test,10.73.0.1 $(devmesh known-hosts | head -n1 | awk '{print $2 " " $3}')"$'\n'
  ssh_reply hub-admin hosts "lap${t}machine${t}10.73.0.2${t}2202${t}22${t}dev${t}-${t}-"$'\n'"pc2${t}machine${t}10.73.0.3${t}2203${t}24${t}dev${t}-${t}-"$'\n'"tablet${t}phone${t}10.73.0.4${t}-${t}-${t}-${t}-${t}-"$'\n'"fon${t}phone${t}10.73.0.6${t}-${t}-${t}-${t}-${t}-"$'\n'"desk${t}machine${t}10.73.0.7${t}2207${t}30${t}dev${t}-${t}-"$'\n'
  unset STUB_ADMIN_CMD
  devmesh bundle >"$STUB_SSH_DIR/hub-admin/bundle"
  printf 'hub.example.test,10.73.0.1 ssh-ed25519 PINNED\n' >"$HOME/.ssh/devmesh_known_hosts"
  dm_refresh >/dev/null
  NOW=$(date +%s)
}

fon() { DM_DOOR_ANY_PLATFORM=1 DM_ID_KEY="$K/fon-client" DM_NAME=fon DM_KIND=phone DM_IP=10.73.0.6 "$@"; }
as() {
  local name=$1
  shift
  DM_ID_KEY="$K/$name-client" DM_NAME=$name DM_KIND=machine "$@"
}
DOOR() { printf '%s/door\n' "$(dirname "$DM_CONF")"; }

# knock_line FROM MESSAGE — what the hub lists for a knock FROM signed over MESSAGE.
knock_line() { printf 'knock %s %s %s\n' "$1" "$(DM_ID_KEY="$K/$1-client" dm_knock_sign "$2")" "$2"; }
# hub_lists LINE... — the hub's answer to "knocks".
hub_lists() {
  local out="token 7"$'\n' l
  for l in "$@"; do out+="$l"$'\n'; done
  ssh_reply hub-admin knocks "$out"
}

@test "knock: the reason is one plain line of at most 140 characters" {
  [ "$(dm_knock_reason need   the $'\t' shots)" = "need the shots" ]
  [ "$(dm_knock_reason $'a\nb')" = "a b" ]
  [ "$(dm_knock_reason "$(printf 'x%.0s' {1..200})" | tr -d '\n' | wc -c)" -eq 140 ]
  [ -z "$(dm_knock_reason)" ]
}

@test "knock: a machine's signed knock is taken by the hub and reaches the phone" {
  mesh
  export STUB_ADMIN_CMD="bash '$REPO/server/sbin/devmesh' _ssh lap"
  as lap run dm_knock_send fon 20m "need the screenshots"
  [ "$status" -eq 0 ]
  run admin knocks fon
  [[ ${lines[1]} == "knock lap "*" devmesh-knock-v1 lap fon 20m "*" need the screenshots" ]]
  # The phone, asking the same hub, sees it once the signature checks out.
  ssh_reply hub-admin knocks "$output"$'\n'
  unset STUB_ADMIN_CMD
  run fon dm_knock_list
  [ "${lines[0]}" = $'token\t'"$(awk '/^token/ {print $2}' "$STUB_SSH_DIR/hub-admin/knocks")" ]
  [[ ${lines[1]} == $'lap\t20m\t'*$'\tneed the screenshots' ]]
}

@test "knock: only machines knock, on phones, for a valid time" {
  mesh
  run dm_knock_send fon 20m
  [[ $status -ne 0 && $output == *"only a machine"* ]]
  as lap run dm_knock_send desk 20m
  [[ $status -ne 0 && $output == *"no phone or tablet"* ]]
  as lap run dm_knock_send fon 9h
  [[ $status -ne 0 && $output == *"invalid time"* ]]
  ! grep -q 'hub-admin knock ' "$STUB_LOG"
}

@test "knock list: a knock is shown only when the machine that the door would let in signed it" {
  mesh
  good="devmesh-knock-v1 lap fon 20m $NOW need the screenshots"
  hub_lists \
    "$(knock_line lap "$good")" \
    "$(knock_line pc2 "devmesh-knock-v1 pc2 fon 20m $NOW not approved")" \
    "knock desk $(DM_ID_KEY="$K/lap-client" dm_knock_sign "devmesh-knock-v1 desk fon 20m $NOW signed by another") devmesh-knock-v1 desk fon 20m $NOW signed by another" \
    "$(knock_line desk "devmesh-knock-v1 desk tablet 20m $NOW for another device")" \
    "$(knock_line desk "devmesh-knock-v1 desk fon 20m $((NOW - 3600)) an old one")" \
    "$(knock_line desk "devmesh-knock-v1 desk fon 9h $NOW too long")" \
    "knock lap $(DM_ID_KEY="$K/lap-client" dm_knock_sign "$good") devmesh-knock-v1 lap fon 4h $NOW need the screenshots"
  run fon dm_knock_list
  [ "$status" -eq 0 ]
  [ "${#lines[@]}" -eq 2 ]
  [ "${lines[1]}" = $'lap\t20m\t'"$NOW"$'\tneed the screenshots' ]
}

@test "knock list: nothing to answer without signed keys, and nothing when the hub is away" {
  hub_lists "knock lap $(printf 'A%.0s' {1..120}) devmesh-knock-v1 lap tablet 20m $NOW hi"
  run dm_knock_list
  [ "${#lines[@]}" -eq 1 ]
  STUB_SSH_DOWN=hub-admin run dm_knock_list
  [ "$status" -ne 0 ]
}

@test "knock answer yes: the door opens for that machine alone, for the time it asked" {
  mesh
  hub_lists "$(knock_line desk "devmesh-knock-v1 desk fon 20m $NOW copy the photos")"
  run fon dm_knock_answer desk yes
  [ "$status" -eq 0 ]
  [ "$(cat "$(DOOR)/authorized_keys")" = "from=\"10.73.0.7\",restrict $(pubof "$K/desk-client") devmesh-door:desk" ]
  left=$(($(cat "$(DOOR)/until") - NOW))
  ((left > 1150 && left <= 1260))
  grep -q 'hub-admin knock-answer desk yes' "$STUB_LOG"
  [[ $(fon dm_door status) == *"(desk)" ]]
}

@test "knock answer: no knock, no door; and \"no\" opens nothing" {
  mesh
  hub_lists
  run fon dm_knock_answer lap yes
  [[ $status -ne 0 && $output == *"no knock from lap"* ]]
  hub_lists "$(knock_line lap "devmesh-knock-v1 lap fon 20m $NOW hi")"
  run fon dm_knock_answer lap no
  [ "$status" -eq 0 ]
  grep -q 'hub-admin knock-answer lap no' "$STUB_LOG"
  ! grep -q '^sshd' "$STUB_LOG"
  [ ! -e "$(DOOR)/authorized_keys" ]
}

@test "knock answer: one more machine enters an open door without closing it" {
  mesh
  fon dm_door open 5m --only lap >/dev/null 2>&1
  pid=$(cat "$(DOOR)/sshd.pid")
  [ "$(wc -l <"$(DOOR)/authorized_keys")" -eq 1 ]
  hub_lists "$(knock_line desk "devmesh-knock-v1 desk fon 1h $NOW hi")"
  run fon dm_knock_answer desk yes
  [ "$status" -eq 0 ]
  [ "$(cat "$(DOOR)/sshd.pid")" = "$pid" ] && kill -0 "$pid"
  [ "$(fon dm_door_guests)" = "lap,desk" ]
  # It asked for an hour: the door now stays open that long, and still closes by itself.
  left=$(($(cat "$(DOOR)/until") - NOW))
  ((left > 3550 && left <= 3660))
  kill -0 "$(cat "$(DOOR)/timer.pid")"
  fon dm_door close >/dev/null 2>&1
}

@test "door open --only: nobody but the named machine, and it must be an approved one" {
  mesh
  run fon dm_door open 10m --only pc2
  [[ $status -ne 0 && $output == *"not an approved machine"* ]]
  [ ! -e "$(DOOR)/authorized_keys" ]
  run fon dm_door open --only lap
  [ "$status" -eq 0 ]
  [ "$(fon dm_door_guests)" = lap ]
  fon dm_door close >/dev/null 2>&1
}

@test "_ui knocks: rows for the panel; a machine has no door to knock on" {
  mesh
  hub_lists "$(knock_line lap "devmesh-knock-v1 lap fon 20m $NOW need the shots")"
  run fon dm_ui_api knocks
  [ "${lines[0]}" = $'token\t7' ]
  [ "${lines[1]}" = $'knock\tlap\t20m\t'"$NOW"$'\tneed the shots' ]
  run dm_ui_api knocks
  [ "$output" = $'token\t0' ]
  run fon dm_ui_api knocks wait nope
  [ "$status" -ne 0 ]
}
