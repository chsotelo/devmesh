# shellcheck shell=bash
# Knocks: a machine asks to be let into a phone or tablet ("dm knock <device> 20m why").
#
# A phone's door is closed until its owner opens it, and nothing listens on a phone, so the
# request travels through the hub: the machine leaves it here, the hub pushes a notification,
# and the phone picks it up when its panel is looked at. The hub is only the mailbox: the
# request is signed by the machine's own key, the phone checks that signature against the
# approver-signed bundle before it shows anything, and opening the door lets in nothing but
# approver-signed machines. A hub that lies can at most make a knock appear or disappear.
#
# State: $DEVMESH_STATE/knocks/<device>/<machine>, three lines:
#   <pending|accepted|declined> <epoch>
#   <signature, base64>
#   <the signed message>

KNOCK_TTL=${KNOCK_TTL:-300}               # a knock nobody answers goes away
KNOCK_ANSWER_TTL=${KNOCK_ANSWER_TTL:-120} # an answer is kept this long for the machine to read
KNOCK_WAIT=${KNOCK_WAIT:-50}              # how long a "wait" holds the connection
readonly KNOCK_MAX_BYTES=2048
# devmesh-knock-v1 <from> <to> <time> <epoch> [reason]
readonly KNOCK_MSG_RE='^devmesh-knock-v1 ([a-z][a-z0-9-]{0,15}) ([a-z][a-z0-9-]{0,15}) ([0-9]{1,3}[mh]) ([0-9]{9,11})( .{1,200})?$'

knock_dir() { printf '%s/knocks/%s\n' "$DEVMESH_STATE" "$1"; }

# knock_kind NAME -> the device's kind, or fails when it is not enrolled.
knock_kind() {
  local row
  valid_name "$1" && row=$(reg_get "$1") || return 1
  reg_field "$row" kind
}

# knock_sweep DEVICE — drops what is too old to matter.
knock_sweep() {
  local dir f state at now
  dir=$(knock_dir "$1")
  [[ -d $dir ]] || return 0
  now=$(now_epoch)
  for f in "$dir"/*; do
    [[ -f $f ]] || continue
    read -r state at <"$f" || state=""
    [[ $at =~ ^[0-9]+$ ]] || at=0
    case $state in
      pending) ((now - at <= KNOCK_TTL)) || rm -f "$f" ;;
      accepted | declined) ((now - at <= KNOCK_ANSWER_TTL)) || rm -f "$f" ;;
      *) rm -f "$f" ;;
    esac
  done
}

# knock <device>   (stdin: the signed message, then its signature)
cmd_knock() {
  local device=${1:-} input msg sig dir kind dur
  (($# == 1)) || die "usage: knock <device> (message and signature on stdin)"
  [[ $(knock_kind "$ADMIN_CALLER") == machine ]] || die "only a machine can knock"
  kind=$(knock_kind "$device") || die "no such device: $device"
  [[ $kind == phone ]] || die "$device is not a phone or tablet: only those have a door"
  input=$(timeout "${ENROLL_TIMEOUT:-10}" head -c "$KNOCK_MAX_BYTES") || true
  ((${#input} < KNOCK_MAX_BYTES)) || die "input too large"
  {
    IFS= read -r msg || true
    IFS= read -r sig || true
  } <<<"$input"
  [[ $msg != *[[:cntrl:]]* && $msg =~ $KNOCK_MSG_RE && ${BASH_REMATCH[1]} == "$ADMIN_CALLER" && ${BASH_REMATCH[2]} == "$device" ]] ||
    die "invalid knock"
  dur=${BASH_REMATCH[3]}
  valid_sig "$sig" || die "invalid signature"
  dir=$(knock_dir "$device")
  mkdir -p "$dir"
  chmod 0700 "$DEVMESH_STATE/knocks" "$dir"
  printf 'pending %s\n%s\n%s\n' "$(now_epoch)" "$sig" "$msg" | atomic_write "$dir/$ADMIN_CALLER" 0600
  # The push names the devices and nothing else: the reason is shown by the phone itself, after
  # it has checked who signed it.
  if notify_allow "$ADMIN_CALLER"; then
    notify "$ADMIN_CALLER knocks on $device" "Open devmesh on $device to let it in ($dur)." door \
      "http://devmesh.localhost:${KNOCK_PANEL_PORT:-7373}/doors"
  fi
  printf 'sent\n'
}

# knock_listing DEVICE -> "knock <from> <signature> <message>" for every knock still waiting.
knock_listing() {
  local dir f state at sig msg
  knock_sweep "$1"
  dir=$(knock_dir "$1")
  [[ -d $dir ]] || return 0
  for f in "$dir"/*; do
    [[ -f $f ]] || continue
    {
      read -r state at || true
      IFS= read -r sig || true
      IFS= read -r msg || true
    } <"$f"
    [[ $state == pending ]] || continue
    printf 'knock %s %s %s\n' "${f##*/}" "$sig" "$msg"
  done
}

# knocks [wait <token>] — the knocks on the caller's door. "token" names what was listed; with
# "wait <token>" the answer is held until the list is no longer that one (or KNOCK_WAIT passes).
cmd_knocks() {
  local list token waited=0
  [[ $# -eq 0 || ($# -eq 2 && $1 == wait && $2 =~ ^[0-9]{1,12}$) ]] || die "usage: knocks [wait <token>]"
  while :; do
    list=$(knock_listing "$ADMIN_CALLER")
    token=$(printf '%s' "$list" | cksum | cut -d' ' -f1)
    if [[ ${1:-} != wait || $token != "$2" ]] || ((waited >= KNOCK_WAIT)); then break; fi
    sleep 1
    waited=$((waited + 1))
  done
  printf 'token %s\n' "$token"
  [[ -z $list ]] || printf '%s\n' "$list"
}

# knock-answer <machine> yes|no — the caller (a phone) answers a knock on its door.
cmd_knock_answer() {
  local from=${1:-} f state at sig msg
  (($# == 2)) && valid_name "$from" && [[ $2 == yes || $2 == no ]] || die "usage: knock-answer <machine> yes|no"
  knock_sweep "$ADMIN_CALLER"
  f="$(knock_dir "$ADMIN_CALLER")/$from"
  [[ -f $f ]] || die "no knock from $from"
  {
    read -r state at || true
    IFS= read -r sig || true
    IFS= read -r msg || true
  } <"$f"
  [[ $state == pending ]] || die "no knock from $from"
  if [[ $2 == yes ]]; then state=accepted; else state=declined; fi
  printf '%s %s\n%s\n%s\n' "$state" "$(now_epoch)" "$sig" "$msg" | atomic_write "$f" 0600
  printf '%s\n' "$state"
}

# knock-state <device> [wait] — what became of the caller's knock: pending, accepted, declined
# or none (never sent, or nobody answered in time). "wait" holds the answer while it is pending.
cmd_knock_state() {
  local device=${1:-} f state waited=0
  valid_name "$device" && [[ $# -eq 1 || ($# -eq 2 && $2 == wait) ]] || die "usage: knock-state <device> [wait]"
  f="$(knock_dir "$device")/$ADMIN_CALLER"
  while :; do
    knock_sweep "$device"
    state=none
    if [[ -f $f ]]; then read -r state _ <"$f" || state=none; fi
    if [[ ${2:-} != wait || $state != pending ]] || ((waited >= KNOCK_WAIT)); then break; fi
    sleep 1
    waited=$((waited + 1))
  done
  printf '%s\n' "$state"
}
