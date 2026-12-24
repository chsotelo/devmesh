# shellcheck shell=bash
# dm knock: a machine (or an agent on it) asks to be let into a phone or tablet.
#
# A door is opened by the device's owner, on the device. Until now the owner had to guess that
# a machine was going to need it. A knock turns that around: the machine says what it needs and
# for how long, the owner sees it on the device and answers with one tap, and the door opens
# for that machine only, for that long.
#
#   on a machine:   dm knock tablet 20m need the screenshots     (waits for the answer)
#   on the device:  the panel shows the knock; "dm knock" lists them in a terminal
#
# The request is signed with the machine's own key (the one an approver signed). The hub only
# carries it. The device shows a knock only after checking that signature against the
# approver-signed bundle, and letting someone in goes through the door's own rules: signed mode,
# approver-signed machines, each pinned to its mesh address.

readonly DM_KNOCK_NS=devmesh-knock
readonly DM_KNOCK_SKEW=600 # seconds a knock's own clock may be off, or old
readonly DM_KNOCK_RE='^devmesh-knock-v1 ([a-z][a-z0-9-]{0,15}) ([a-z][a-z0-9-]{0,15}) ([0-9]{1,3}[mh]) ([0-9]{9,11})( (.{1,200}))?$'

# dm_knock_reason WORDS... — one plain line of at most 140 characters.
dm_knock_reason() {
  local r
  r=$(printf '%s' "$*" | tr -s '[:cntrl:][:space:]' ' ')
  r=${r# }
  r=${r% }
  printf '%s\n' "${r:0:140}"
}

# dm_knock_msg FROM TO TIME EPOCH [REASON]
dm_knock_msg() {
  printf 'devmesh-knock-v1 %s %s %s %s%s\n' "$1" "$2" "$3" "$4" "${5:+ $5}"
}

dm_knock_sign() {
  printf '%s\n' "$1" | ssh-keygen -Y sign -f "$(dm_trust_key_file)" -n "$DM_KNOCK_NS" 2>/dev/null | base64 | tr -d '\n'
}

# dm_knock_verify KEY NAME SIGNATURE MESSAGE — SIGNATURE is NAME's (whose key is KEY) over MESSAGE.
dm_knock_verify() {
  local key=$1 name=$2 sig=$3 msg=$4 work rc=1
  tr_valid_sig "$sig" || return 1
  work=$(mktemp -d) || return 1
  printf '%s namespaces="%s" %s\n' "$name" "$DM_KNOCK_NS" "$key" >"$work/allowed"
  if printf '%s' "$sig" | base64 -d >"$work/sig" 2>/dev/null &&
    printf '%s\n' "$msg" | ssh-keygen -Y verify -f "$work/allowed" -I "$name" -n "$DM_KNOCK_NS" -s "$work/sig" >/dev/null 2>&1; then
    rc=0
  fi
  rm -rf "${work:?}"
  return $rc
}

# dm_knock_send DEVICE TIME [REASON] — leaves the knock on the hub.
dm_knock_send() {
  local device=$1 dur=$2 reason=${3:-} msg sig
  [[ ${DM_KIND:-} == machine ]] || dm_die "only a machine knocks (on a phone or tablet, open the door: dm door open)"
  [[ $device =~ ^[a-z][a-z0-9-]{0,15}$ && $(dm_host_field "$device" kind) == phone ]] ||
    dm_die "no phone or tablet called '$device' (dm ls)"
  dm_door_seconds "$dur" >/dev/null || dm_die "invalid time '$dur' (use 20m, 2h; from 1m to 4h)"
  [[ -r $(dm_trust_key_file) ]] || dm_die "missing $(dm_trust_key_file)"
  msg=$(dm_knock_msg "$DM_NAME" "$device" "$dur" "$(date +%s)" "$reason")
  sig=$(dm_knock_sign "$msg")
  tr_valid_sig "$sig" || dm_die "could not sign the knock"
  # shellcheck disable=SC2029 # a validated device name, meant to be sent
  printf '%s\n%s\n' "$msg" "$sig" | ssh "${DM_SSH_PROBE[@]}" hub-admin knock "$device" >/dev/null ||
    dm_die "the hub did not take the knock"
}

# dm_knock_await DEVICE SECONDS — 0 the door is open for this machine, 1 declined, 2 no answer.
dm_knock_await() {
  local device=$1 left=$2 state start
  start=$(date +%s)
  while :; do
    state=$(ssh -n "${DM_SSH_PROBE[@]}" hub-admin knock-state "$device" wait 2>/dev/null) || state=error
    case $state in
      accepted) break ;;
      declined) return 1 ;;
      none) return 2 ;;
      pending) ;;
      *) sleep 3 ;;
    esac
    (($(date +%s) - start < left)) || return 2
  done
  # Accepted: the door takes a moment to be there.
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    if ssh -o BatchMode=yes -o ConnectTimeout=4 "$device-door" true </dev/null >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  return 3
}

# dm_knock_list [wait TOKEN] — the knocks on this device's door that check out, one per line:
# "<machine> <time> <epoch> <reason>" (tab-separated). First line: "token <n>" (what to wait on).
dm_knock_list() {
  local out token="" from sig msg verified="" keys="" key now to dur at reason
  if [[ ${1:-} == wait ]]; then
    out=$(ssh -n -o BatchMode=yes -o ConnectTimeout="${DM_CONNECT_TIMEOUT:-4}" -o ServerAliveInterval=20 \
      hub-admin knocks wait "${2:-0}" 2>/dev/null) || return 1
  else
    out=$(ssh -n "${DM_SSH_PROBE[@]}" hub-admin knocks 2>/dev/null) || return 1
  fi
  token=$(sed -n 's/^token \([0-9]\{1,12\}\)$/\1/p' <<<"$out" | head -n1)
  printf 'token\t%s\n' "${token:-0}"
  grep -q '^knock ' <<<"$out" || return 0
  # Without signed keys nobody can be let in, so there is nothing to answer.
  dm_trust_active || return 0
  verified=$(dm_door_verified) || return 0
  keys=$(dm_door_authorized "$verified" "$DM_CACHE/hosts.tsv")
  now=$(date +%s)
  while read -r _ from sig msg; do
    [[ $msg != *[[:cntrl:]]* && $msg =~ $DM_KNOCK_RE ]] || continue
    to=${BASH_REMATCH[2]} dur=${BASH_REMATCH[3]} at=${BASH_REMATCH[4]} reason=${BASH_REMATCH[6]:-}
    [[ ${BASH_REMATCH[1]} == "$from" && $to == "${DM_NAME:-}" ]] || continue
    dm_door_seconds "$dur" >/dev/null || continue
    ((at <= now + DM_KNOCK_SKEW && now - at <= DM_KNOCK_SKEW)) || continue
    # The key the door would let in for that name: nobody else can have signed this.
    key=$(awk -v n="devmesh-door:$from" '$NF == n {print $(NF - 2) " " $(NF - 1); exit}' <<<"$keys")
    if [[ -n $key ]] && dm_knock_verify "$key" "$from" "$sig" "$msg"; then
      printf '%s\t%s\t%s\t%s\n' "$from" "$dur" "$at" "$reason"
    fi
  done < <(grep '^knock ' <<<"$out")
}

# dm_knock_answer MACHINE yes|no — on the device. "yes" opens the door for that machine only,
# for the time it asked (or adds it to a door that is already open).
dm_knock_answer() {
  local from=${1:-} answer=${2:-} dur="" f d
  [[ $from =~ ^[a-z][a-z0-9-]{0,15}$ && ($answer == yes || $answer == no) ]] || dm_die "usage: dm knock answer <machine> yes|no"
  if [[ $answer == no ]]; then
    ssh -n "${DM_SSH_PROBE[@]}" hub-admin knock-answer "$from" no >/dev/null || dm_die "the hub did not take the answer"
    dm_info "declined: $from stays out"
    return 0
  fi
  # Asked again and checked again: what is opened is what was signed, not what a page said.
  while IFS=$'\t' read -r f d _; do
    [[ $f == "$from" ]] && dur=$d
  done < <(dm_knock_list)
  [[ -n $dur ]] || dm_die "there is no knock from $from (it may have expired)"
  if dm_door_pid >/dev/null; then
    dm_door_admit "$from" "$(dm_door_seconds "$dur")"
  else
    dm_door_open "$dur" "$from"
  fi
  ssh -n "${DM_SSH_PROBE[@]}" hub-admin knock-answer "$from" yes >/dev/null || true
}

dm_knock() {
  local device dur=30m wait=1 secs rc args=()
  while (($#)); do
    case $1 in
      --no-wait) wait=0 ;;
      *) args+=("$1") ;;
    esac
    shift
  done
  set -- "${args[@]}"
  if [[ $(dm_platform) == termux || -n ${DM_DOOR_ANY_PLATFORM:-} ]] && [[ ${DM_KIND:-} != machine ]]; then
    case ${1:-list} in
      list | ls)
        dm_knock_list | awk -F'\t' '$1 != "token" {printf "%-14s %-5s %s\n", $1, $2, $4; n++} END {if (!n) print "nobody is knocking"}'
        ;;
      answer) dm_knock_answer "${2:-}" "${3:-}" ;;
      *) dm_die "usage: dm knock [list] | dm knock answer <machine> yes|no" ;;
    esac
    return
  fi
  device=${1:-}
  [[ -n $device ]] || dm_die "usage: dm knock <phone> [20m|2h] [why you need it] [--no-wait]"
  shift
  if [[ ${1:-} =~ ^[0-9]{1,3}[mh]$ ]]; then
    dur=$1
    shift
  fi
  dm_hosts >/dev/null
  dm_knock_send "$device" "$dur" "$(dm_knock_reason "$*")"
  if ((! wait)); then
    dm_info "knocked on $device: waiting for its owner to answer there"
    return 0
  fi
  secs=${DM_KNOCK_WAIT:-180}
  dm_info "knocked on $device ($dur): answer on the device (waiting up to $((secs / 60)) min)…"
  rc=0
  dm_knock_await "$device" "$secs" || rc=$?
  case $rc in
    0) dm_info "let in for $dur: ssh $device-door" ;;
    1) dm_die "$device said no" ;;
    2) dm_die "nobody answered on $device" ;;
    *) dm_die "$device said yes, but its door does not answer (is its WireGuard tunnel on?)" ;;
  esac
}
