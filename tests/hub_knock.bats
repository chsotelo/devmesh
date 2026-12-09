#!/usr/bin/env bats
# Knocks on the hub: the mailbox between a machine that asks and the phone that answers.

load helpers

setup() {
  setup_hub
  enroll_machine lap
  enroll_machine desk
  enroll_phone tablet
  export KNOCK_WAIT=0
  SIG=$(printf 'A%.0s' {1..120})
}

admin() { SSH_ORIGINAL_COMMAND=$1 devmesh _ssh "${2:-tablet}"; }

# knock FROM TO [MESSAGE] — FROM leaves a knock on TO's door.
knock() {
  local msg=${3:-"devmesh-knock-v1 $1 $2 20m 1700000000 need the screenshots"}
  printf '%s\n%s\n' "$msg" "$SIG" | admin "knock $2" "$1"
}

@test "knock: a machine's knock reaches the phone it names, with its signature" {
  run knock lap tablet
  [ "$status" -eq 0 ]
  [ "$output" = sent ]
  run admin knocks tablet
  [ "$status" -eq 0 ]
  [[ ${lines[0]} =~ ^token\ [0-9]+$ ]]
  [ "${lines[1]}" = "knock lap $SIG devmesh-knock-v1 lap tablet 20m 1700000000 need the screenshots" ]
  # Nobody else sees it.
  run admin knocks desk
  [ "${#lines[@]}" -eq 1 ]
}

@test "knock: the push names the devices, opens the panel, and never carries the reason" {
  export NTFY_URL=https://ntfy.example.test NTFY_TOKEN=tk_secret
  knock lap tablet
  grep -q 'Title: lap knocks on tablet' "$STUB_LOG"
  grep -q 'Click: http://devmesh.localhost:7373/doors' "$STUB_LOG"
  ! grep -q 'screenshots' "$STUB_LOG"
}

@test "knock: only machines knock, and only on phones" {
  run knock tablet tablet "devmesh-knock-v1 tablet tablet 20m 1700000000"
  [ "$status" -ne 0 ]
  [[ $output == *"only a machine"* ]]
  run knock lap desk "devmesh-knock-v1 lap desk 20m 1700000000"
  [ "$status" -ne 0 ]
  [[ $output == *"not a phone"* ]]
  run knock lap ghost "devmesh-knock-v1 lap ghost 20m 1700000000"
  [ "$status" -ne 0 ]
}

@test "knock: a message that names someone else, or is malformed, is refused" {
  for msg in \
    "devmesh-knock-v1 desk tablet 20m 1700000000 hi" \
    "devmesh-knock-v1 lap phone2 20m 1700000000 hi" \
    "devmesh-knock-v1 lap tablet forever 1700000000 hi" \
    "devmesh-knock-v2 lap tablet 20m 1700000000 hi" \
    "devmesh-knock-v1 lap tablet 20m 1700000000 $(printf 'x%.0s' {1..300})" \
    $'devmesh-knock-v1 lap tablet 20m 1700000000 a\tb'; do
    run knock lap tablet "$msg"
    [ "$status" -ne 0 ] || {
      echo "accepted: $msg"
      return 1
    }
  done
  SIG=short run knock lap tablet
  [ "$status" -ne 0 ]
  run admin knocks tablet
  [ "${#lines[@]}" -eq 1 ]
}

@test "knock: the phone's answer is what the machine reads, and only the phone can give it" {
  knock lap tablet
  run admin "knock-state tablet" lap
  [ "$output" = pending ]
  run admin "knock-answer lap yes" desk
  [ "$status" -ne 0 ]
  run admin "knock-answer lap yes" tablet
  [ "$output" = accepted ]
  run admin "knock-state tablet" lap
  [ "$output" = accepted ]
  # Answered: it no longer waits on the door, and cannot be answered twice.
  run admin knocks tablet
  [ "${#lines[@]}" -eq 1 ]
  run admin "knock-answer lap no" tablet
  [ "$status" -ne 0 ]
  # Another machine has no knock of its own there.
  run admin "knock-state tablet" desk
  [ "$output" = none ]
}

@test "knock: declined, and forgotten when nobody answers in time" {
  export DEVMESH_NOW=1700000000
  knock lap tablet
  knock desk tablet "devmesh-knock-v1 desk tablet 1h 1700000000"
  run admin "knock-answer desk no" tablet
  [ "$output" = declined ]
  DEVMESH_NOW=1700000301 run admin "knock-state tablet" lap
  [ "$output" = none ]
  DEVMESH_NOW=1700000301 run admin knocks tablet
  [ "${#lines[@]}" -eq 1 ]
}

@test "knock: a newer knock from the same machine replaces the older one" {
  knock lap tablet
  knock lap tablet "devmesh-knock-v1 lap tablet 1h 1700000050 again"
  run admin knocks tablet
  [ "${#lines[@]}" -eq 2 ]
  [[ ${lines[1]} == *" 1h 1700000050 again" ]]
}

@test "knock: waiting returns at once when the list is not the one already seen" {
  knock lap tablet
  token=$(admin knocks tablet | awk '/^token/ {print $2}')
  run admin "knocks wait 1" tablet
  [[ ${lines[0]} == "token $token" ]]
  [ "${#lines[@]}" -eq 2 ]
  run admin "knocks wait $token" tablet
  [[ ${lines[0]} == "token $token" ]]
  run admin "knocks wait nope" tablet
  [ "$status" -ne 0 ]
}

@test "knock: pushes are limited per machine" {
  export NTFY_URL=https://ntfy.example.test NTFY_TOKEN=tk_secret NOTIFY_BURST=2
  for _ in 1 2 3 4; do knock lap tablet; done
  [ "$(grep -c 'Title: lap knocks on tablet' "$STUB_LOG")" -eq 2 ]
}
