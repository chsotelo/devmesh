# shellcheck shell=bash
# dm ui / dm _ui: the web panel and the interface it is built on.
#
# "dm _ui <verb> [args]" is the only thing the panel's server (ui/, a Go binary) ever runs. It
# is non-interactive, takes validated arguments and prints rows of tab-separated fields, the
# first field naming the row. No verb prints a key, and nothing here trusts its caller more
# than a person typing "dm": the checks of the commands underneath still apply (a device is
# approved only when the fingerprint tails typed by the user match, and so on).
#
# Answers a command would ask on the terminal (fingerprint tails) are read from stdin, one per
# line, in the order the command asks for them.

readonly DM_UI_NAME_RE='^[a-z][a-z0-9-]{0,15}$'

# dm_ui_row TAG [FIELD...] — one row; control characters (TAB and newline included) in a field
# become spaces, so a field can never start a new row or shift the columns.
dm_ui_row() {
  local out=$1 f
  shift
  for f in "$@"; do
    f=${f//[[:cntrl:]]/ }
    out+=$'\t'${f:--}
  done
  printf '%s\n' "$out"
}

# dm_ui_host NAME [KIND] — NAME is a device of the list (of that kind), or the command stops.
dm_ui_host() {
  local name=${1:-} want=${2:-} kind
  [[ $name =~ $DM_UI_NAME_RE ]] || dm_die "invalid device name"
  dm_hosts >/dev/null
  kind=$(dm_host_field "$name" kind)
  [[ -n $kind ]] || dm_die "no device '$name'"
  [[ -z $want || $kind == "$want" ]] || dm_die "$name is not a $want"
}

dm_ui_signed() { (dm_trust_active) >/dev/null 2>&1; }

# self: name kind ip platform version trust(signed|open) approver(0|1) hub lang
dm_ui_self() {
  local trust=open approver=0
  if dm_ui_signed; then trust=signed; fi
  if dm_trust_is_approver; then approver=1; fi
  dm_ui_row self "${DM_NAME:-}" "${DM_KIND:-}" "${DM_IP:-}" "$(dm_platform)" "$(dm_version)" \
    "$trust" "$approver" "${DM_HUB_HOST:-}" "$(dm_lang)"
}

# hub: reachable(0|1) version
dm_ui_hub() {
  local v
  v=$(ssh -n "${DM_SSH_PROBE[@]}" hub-admin version 2>/dev/null | head -n1) || v=""
  if [[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then dm_ui_row hub 1 "$v"; else dm_ui_row hub 0 -; fi
}

# device: name kind ip color user lan mac   (one row per device of the cached list)
dm_ui_devices() {
  local name kind ip port color user lan mac
  while IFS=$'\t' read -r name kind ip port color user lan mac; do
    [[ -n $name ]] || continue
    dm_ui_row device "$name" "$kind" "$ip" "$color" "$user" "$lan" "$mac"
  done < <(dm_hosts)
}

# status: host path(self|lan|mesh|tunnel|offline|na) suspend(0|1) off(0|1) wake(0|1) why text
# "text" is the catalog sentence for "why" (empty when an action is possible).
dm_ui_status() {
  local host=$1 kind path=offline alias line s=0 o=0 w=0 why=unsupported text=""
  dm_ui_host "$host"
  kind=$(dm_host_field "$host" kind)
  if [[ $kind != machine ]]; then
    path=na
    if dm_is_self "$host"; then path=self; fi
    dm_ui_row status "$host" "$path" 0 0 0 unsupported ""
    return 0
  fi
  if dm_is_self "$host"; then
    path=self
  elif alias=$(dm_path "$host" 2>/dev/null </dev/null); then
    case $alias in
      "$host-l") path=lan ;;
      "$host-b") path=tunnel ;;
      *) path=mesh ;;
    esac
  fi
  line=$(dm_power_check "$host" </dev/null) || line=""
  if [[ $line =~ suspend=([01])\ off=([01])\ wake=([01])\ why=([a-z-]+) ]]; then
    s=${BASH_REMATCH[1]} o=${BASH_REMATCH[2]} w=${BASH_REMATCH[3]} why=${BASH_REMATCH[4]}
  fi
  if ((s + o + w == 0)); then text=$(dm_power_why "$why"); fi
  dm_ui_row status "$host" "$path" "$s" "$o" "$w" "$why" "$text"
}

# power HOST suspend|off|wake — the confirmation of "off" is the panel's job.
dm_ui_power() {
  local host=${1:-} action=${2:-}
  dm_ui_host "$host" machine
  case $action in
    suspend | off | wake) ;;
    *) dm_die "usage: dm _ui power HOST suspend|off|wake" ;;
  esac
  dm_power "$host" "$action" </dev/null >/dev/null
  dm_ui_row ok power "$host" "$action"
}

# doors: role(host|visitor) can_open(0|1) why      then one "door" row per door:
# door: device state(open|closed|unavailable) closes_at(epoch, 0 when unknown) guests
# guests: the machines an open door lets in, comma-separated (only the host knows).
# A phone or tablet is the host of its own door; a machine is a visitor of everyone's.
dm_ui_doors() {
  local name state until=0 can=1 why="" tmp guests=""
  if [[ $(dm_platform) == termux || -n ${DM_DOOR_ANY_PLATFORM:-} ]]; then
    if ! dm_ui_signed; then
      can=0 why=open-mode
    elif dm_trust_is_approver; then
      can=0 why=approver
    fi
    state=closed
    if dm_door_pid >/dev/null; then
      state=open
      until=$(cat "$(dm_door_dir)/until" 2>/dev/null) || until=0
      [[ $until =~ ^[0-9]+$ ]] || until=0
      guests=$(dm_door_guests)
    fi
    dm_ui_row doors host "$can" "$why"
    dm_ui_row door "${DM_NAME:-}" "$state" "$until" "$guests"
    return 0
  fi
  dm_ui_row doors visitor 0 ""
  tmp=$(mktemp -d)
  # Only aliases "dm refresh" wrote are tried: an unknown "<name>-door" would be a DNS lookup.
  for name in $(dm_hosts phone | cut -f1); do
    if grep -qx "Host $name-door" "$HOME/.ssh/config.d/devmesh-door" 2>/dev/null; then
      (
        if ssh -o BatchMode=yes -o ConnectTimeout=4 "$name-door" true </dev/null >/dev/null 2>&1; then
          printf 'open\n' >"$tmp/$name"
        else
          printf 'closed\n' >"$tmp/$name"
        fi
      ) &
    else
      printf 'unavailable\n' >"$tmp/$name"
    fi
  done
  wait
  for name in $(dm_hosts phone | cut -f1); do
    dm_ui_row door "$name" "$(cat "$tmp/$name" 2>/dev/null || printf 'closed')" 0 ""
  done
  rm -rf "${tmp:?}"
}

dm_ui_door_open() {
  local dur=${1:-30m}
  dm_door_seconds "$dur" >/dev/null || dm_die "invalid time '$dur'"
  dm_door_open "$dur" </dev/null >/dev/null
  dm_ui_row ok door open
}

dm_ui_door_close() {
  dm_door_close </dev/null >/dev/null 2>&1
  dm_ui_row ok door close
}

# knocks [wait TOKEN] — on a phone or tablet: who asks to be let in.
# token: n (what "wait" waits on)   knock: machine time asked_at(epoch) reason
# Only knocks whose signature checks out are listed. With "wait TOKEN" the answer is held by
# the hub until the list is no longer the one TOKEN names.
dm_ui_knocks() {
  local a b c d
  [[ $# -eq 0 || ($# -eq 2 && $1 == wait && $2 =~ ^[0-9]{1,12}$) ]] || dm_die "usage: dm _ui knocks [wait TOKEN]"
  if [[ $(dm_platform) != termux && -z ${DM_DOOR_ANY_PLATFORM:-} ]]; then
    dm_ui_row token 0
    return 0
  fi
  dm_hosts >/dev/null
  while IFS=$'\t' read -r a b c d; do
    if [[ $a == token ]]; then dm_ui_row token "$b"; else dm_ui_row knock "$a" "$b" "$c" "$d"; fi
  done < <(dm_knock_list "$@" || printf 'token\t0\n')
}

# knock-answer MACHINE yes|no
dm_ui_knock_answer() {
  dm_hosts >/dev/null
  dm_knock_answer "${1:-}" "${2:-}" </dev/null >/dev/null
  dm_ui_row ok knock "${1:-}" "${2:-}"
}

# knock DEVICE TIME [REASON...] — from a machine; does not wait for the answer.
dm_ui_knock() {
  local device=${1:-} dur=${2:-}
  dm_ui_host "$device" phone
  shift 2 || true
  dm_knock_send "$device" "$dur" "$(dm_knock_reason "$*")"
  dm_ui_row ok knock "$device" "$dur"
}

# send HOST FILE... — copies files into the machine's inbox (~/devmesh-inbox).
# sent: machine folder count
dm_ui_send() {
  local host=${1:-} dest f n=0
  dm_ui_host "$host" machine
  shift
  (($# >= 1 && $# <= 50)) || dm_die "usage: dm _ui send HOST FILE..."
  for f in "$@"; do
    [[ $f == /* && -f $f && ! -L $f ]] || dm_die "not a file: ${f##*/}"
  done
  dest=$(dm_run "$host" dm _dest inbox </dev/null) || dm_die "$host is unreachable"
  [[ $dest =~ ^/[A-Za-z0-9._/@+-]+$ ]] || dm_die "unexpected answer from $host"
  for f in "$@"; do
    dm_scp "$host" "$f" "@HOST@:$dest/" </dev/null || dm_die "could not copy ${f##*/} to $host"
    n=$((n + 1))
  done
  dm_ui_row sent "$host" "$dest" "$n"
}

# port: number process   (listening TCP ports of a machine)
dm_ui_ports() {
  local host=${1:-} out port proc
  dm_ui_host "$host" machine
  out=$(dm_run "$host" dm _ports </dev/null) || dm_die "$host is unreachable"
  while IFS=$'\t' read -r port proc; do
    [[ $port =~ ^[0-9]{1,5}$ ]] || continue
    dm_ui_row port "$port" "${proc:0:40}"
  done <<<"$out"
}

# dm_ui_forward_rows — "pid lport rport alias" for every forward "dm port" started.
dm_ui_forward_rows() {
  local pid args
  while read -r pid args; do
    [[ $pid =~ ^[0-9]+$ && $args =~ ^ssh\ .*-L\ 127\.0\.0\.1:([0-9]+):127\.0\.0\.1:([0-9]+)\ ([a-z][a-z0-9-]*)$ ]] || continue
    printf '%s %s %s %s\n' "$pid" "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}"
  done < <(ps -u "$(id -u)" -o pid=,args= 2>/dev/null || true)
}

# forward: local_port remote_port machine
dm_ui_forwards() {
  local pid lport rport alias host
  dm_hosts >/dev/null
  while read -r pid lport rport alias; do
    host=$alias
    [[ -n $(dm_host_field "$alias" name) ]] || host=${alias%-[lb]}
    dm_ui_row forward "$lport" "$rport" "$host"
  done < <(dm_ui_forward_rows)
}

dm_ui_forward() {
  local host=${1:-} port=${2:-} lport
  dm_ui_host "$host" machine
  [[ $port =~ ^[0-9]{1,5}$ ]] || dm_die "invalid port"
  ((10#$port >= 1 && 10#$port <= 65535)) || dm_die "invalid port"
  lport=$(dm_port_start "$host" "$((10#$port))") || dm_die "could not forward $host:$port"
  dm_ui_row forward "$lport" "$((10#$port))" "$host"
}

dm_ui_forward_stop() {
  local want=${1:-} pid lport rport alias found=0
  [[ $want =~ ^[0-9]{1,5}$ ]] || dm_die "invalid port"
  while read -r pid lport rport alias; do
    [[ $lport == "$want" ]] || continue
    kill "$pid" 2>/dev/null || true
    found=1
  done < <(dm_ui_forward_rows)
  ((found)) || dm_die "no forward on port $want"
  dm_ui_row ok forward stop
}

# mesh: supported(0|1) firewall(on|off)   open: rule label   lan: cidr router   (the mesh firewall, read only)
dm_ui_mesh() {
  local entry
  if [[ $(dm_platform) != linux ]]; then
    dm_ui_row mesh 0
    return 0
  fi
  dm_ui_row mesh 1 "$(dm_mesh_fw)"
  dm_ui_row open tcp/22 ssh
  dm_ui_row open udp/60000-61000 mosh
  dm_ui_row open icmp ping
  # shellcheck disable=SC2086 # the lists are space-separated
  for entry in ${DM_MESH_OPEN:-}; do dm_ui_row open "$entry" extra; done
  # shellcheck disable=SC2086
  for entry in ${DM_LAN_TRUST:-}; do dm_ui_row lan "${entry%@*}" "${entry#*@}"; done
}

# pending: name kind enrolled_at origin need(client|host|client+host)   — never the keys.
dm_ui_pending() {
  local rows name kind at origin need
  rows=$(dm_approve_rows)
  while IFS=$'\t' read -r name kind _ _ at origin need; do
    [[ -n $name ]] || continue
    dm_ui_row pending "$name" "$kind" "$at" "$origin" "$need"
  done <<<"$rows"
}

# approve NAME [signer] — the fingerprint tails come on stdin, as "dm approve" asks for them.
dm_ui_approve() {
  local name=${1:-} args=()
  [[ $name =~ $DM_UI_NAME_RE ]] || dm_die "invalid device name"
  args=("$name")
  case ${2:-} in
    "") ;;
    signer) args+=(--signer) ;;
    *) dm_die "usage: dm _ui approve NAME [signer]" ;;
  esac
  dm_approve "${args[@]}" >/dev/null
  dm_ui_row ok approve "$name"
}

# mode: signed|open   fp: client|host fingerprint   approver: name fingerprint
# me: approver(0|1)   waiting: count
dm_ui_trust() {
  local allowed name key f pending
  allowed=$(dm_allowed_signers)
  dm_ui_row mode "$(tr_mode "$allowed" "${DM_TRUST:-}")"
  if f=$(dm_trust_key_file) && [[ -r $f.pub ]]; then
    dm_ui_row fp client "$(tr_fingerprint "$(dm_trust_my_pub)")"
  fi
  for f in /etc/ssh/ssh_host_ed25519_key.pub "$(dirname "$(dm_conf_file)")/ssh_host_ed25519_key.pub"; do
    if [[ -r $f ]]; then
      dm_ui_row fp host "$(tr_fingerprint "$(awk '{print $1 " " $2}' "$f")")"
      break
    fi
  done
  if [[ -s $allowed ]]; then
    while IFS=$'\t' read -r name key; do
      dm_ui_row approver "$name" "$(tr_fingerprint "$key")"
    done < <(awk '{print $1 "\t" $3 " " $4}' "$allowed")
  fi
  if dm_trust_is_approver; then dm_ui_row me 1; else dm_ui_row me 0; fi
  pending=$(ssh -n "${DM_SSH_PROBE[@]}" hub-admin pending 2>/dev/null | grep -c . || true)
  dm_ui_row waiting "${pending:-0}"
}

# invite NAME [LAN|-] [watch] — join: the line to paste on the new device; note: hub text;
# qr: the line as an SVG picture, base64 (only where qrencode is installed).
dm_ui_invite() {
  local name=${1:-} lan=${2:--} watch=0 out join note
  [[ $lan == - ]] && lan=""
  case ${3:-} in
    "") ;;
    watch) watch=1 ;;
    *) dm_die "usage: dm _ui invite NAME [LAN|-] [watch]" ;;
  esac
  out=$(dm_add_request "$name" "$lan" "$watch")
  join=$(sed -n 's/^JOIN: //p' <<<"$out" | head -n1)
  [[ -n $join ]] || dm_die "unexpected answer from the hub"
  dm_ui_row join "$join"
  while IFS= read -r note; do
    [[ -n $note ]] && dm_ui_row note "$(dm_trust_clean "$note")"
  done < <(grep -v '^JOIN: ' <<<"$out" || true)
  if command -v qrencode >/dev/null; then
    dm_ui_row qr "$(qrencode -t SVG -m 2 -o - -- "$join" 2>/dev/null | base64 | tr -d '\n')"
  fi
}

# remove NAME — like "dm rm" for a named device. This device itself is refused: the panel would
# lose the access it runs on (use "dm rm" in a terminal for that).
dm_ui_remove() {
  local name=${1:-}
  dm_ui_host "$name"
  dm_is_self "$name" && dm_die "this is the device you are on: remove it from a terminal (dm rm)"
  dm_rm_device "$name" >/dev/null
  dm_ui_row ok remove "$name"
}

# notify: on|off|unavailable
dm_ui_notify() {
  local action=${1:-status} out
  case $action in on | off | status) ;; *) dm_die "usage: dm _ui notify [on|off|status]" ;; esac
  if ! command -v python3 >/dev/null 2>&1; then
    dm_ui_row notify unavailable
    return 0
  fi
  out=$(dm_notify "$action")
  dm_ui_row notify "${out%% *}"
}

# update: current available(- when the hub did not answer) newer(0|1) mode(auto|manual|system)
# auto: the panel installs a newer client by itself (signed mode only: the bundle is verified
# against this device's approvers). manual: the user starts it. system: a Linux machine, which
# updates through its own timer (devmesh-update.timer) because installing needs root.
dm_ui_update_check() {
  local cur remote newer=0 mode=manual
  cur=$(dm_version)
  remote=$(ssh -n "${DM_SSH_PROBE[@]}" hub-admin version 2>/dev/null | head -n1) || remote=""
  [[ $remote =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || remote=""
  if [[ -n $remote ]] && dm_newer "$remote" "$cur"; then newer=1; fi
  if [[ $(dm_platform) == linux ]]; then
    mode=system
  elif [[ ${DM_AUTO_UPDATE:-1} == 1 ]] && dm_ui_signed; then
    mode=auto
  fi
  dm_ui_row update "$cur" "$remote" "$newer" "$mode"
}

dm_ui_api() {
  local verb=${1:-}
  shift || true
  case $verb in
    self) dm_ui_self ;;
    hub) dm_ui_hub ;;
    devices) dm_ui_devices ;;
    status) dm_ui_status "${1:-}" ;;
    power) dm_ui_power "$@" ;;
    doors) dm_ui_doors ;;
    door-open) dm_ui_door_open "$@" ;;
    door-close) dm_ui_door_close ;;
    send) dm_ui_send "$@" ;;
    knocks) dm_ui_knocks "$@" ;;
    knock-answer) dm_ui_knock_answer "$@" ;;
    knock) dm_ui_knock "$@" ;;
    ports) dm_ui_ports "$@" ;;
    forwards) dm_ui_forwards ;;
    forward) dm_ui_forward "$@" ;;
    forward-stop) dm_ui_forward_stop "$@" ;;
    mesh) dm_ui_mesh ;;
    pending) dm_ui_pending ;;
    approve) dm_ui_approve "$@" ;;
    trust) dm_ui_trust ;;
    invite) dm_ui_invite "$@" ;;
    remove) dm_ui_remove "$@" ;;
    notify) dm_ui_notify "$@" ;;
    update-check) dm_ui_update_check ;;
    refresh)
      dm_refresh >/dev/null
      dm_ui_row ok refresh
      ;;
    *) dm_die "unknown panel verb: ${verb:0:20}" ;;
  esac
}

# --- dm ui: start the panel ----------------------------------------------------------------

# dm_ui_bin — the panel's server: DM_UI_BIN, the installed one, or the one built in a checkout.
dm_ui_bin() {
  local share c
  share=$(dm_share_dir)
  for c in "${DM_UI_BIN:-}" "$share/libexec/dm-ui" "$share/../ui/bin/dm-ui"; do
    if [[ -n $c && -x $c ]]; then
      printf '%s\n' "$c"
      return 0
    fi
  done
  return 1
}

# dm ui [link|status|start|stop|serve] — the panel listens on this device only and runs "dm" as
# you. The system keeps it running (systemd, launchd, or the Termux shell); "dm ui" opens it in
# the browser already signed in.
# "dm share FILE..." (what the Android share sheet runs through Termux) is "dm ui share".
dm_ui() {
  local bin
  bin=$(dm_ui_bin) || dm_die "the web panel is not installed on this device (from a checkout: make ui)"
  DM_UI_DM=$DM_SELF exec "$bin" "$@"
}
