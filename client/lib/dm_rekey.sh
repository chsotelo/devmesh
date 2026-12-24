# shellcheck shell=bash
# dm trust rekey: the owner device stops signing with the key it logs in with.
#
# The login key (~/.ssh/id_devmesh) has no passphrase, because it is used all day by programs. As
# long as the same key signs approvals and client bundles, whoever gets a shell on this device can
# copy it and approve anything. After "rekey":
#   ~/.ssh/id_devmesh_sign  signs, is protected by a passphrase and logs in nowhere
#   ~/.ssh/id_devmesh       a NEW login key; the old one is revoked, copies of it included
# Everything the old key had signed is signed again by the new one. All of it reaches the hub in
# one message that it takes whole or not at all. Other devices need nothing: the new signing key
# comes signed by the old one, which they trust until they see its revocation in the same bundle.

# dm_rekey_taken — the hub already serves the staged signing key (an earlier run was cut short
# after the hub took it). Both login keys are offered: only one of them is valid by now.
dm_rekey_taken() {
  local sign=$1 login=$2 pub
  pub=$(awk '{print $1 " " $2}' "$sign.next.pub" 2>/dev/null) && [[ -n $pub ]] || return 1
  ssh -n -i "$login.next" -o ControlPath=none -o ConnectTimeout=6 hub-admin bundle 2>/dev/null |
    grep -F "signer $DM_NAME $pub " >/dev/null
}

# The login key first: without it this device is out; the signing key is found again by a rerun.
dm_rekey_finish() {
  local sign=$1 login=$2 f
  for f in "$login" "$sign"; do
    [[ -e $f.next ]] || continue
    mv -f "$f.next.pub" "$f.pub"
    mv -f "$f.next" "$f"
  done
  # Shared connections opened with the old key end now.
  ssh -O exit hub-admin >/dev/null 2>&1 || true
  dm_refresh >/dev/null 2>&1 || dm_info "run dm refresh when the hub answers"
  dm_info "done: approvals and updates are now signed with $sign (it asks for its passphrase)"
  dm_info "the old key is revoked; machines take the new login key within a minute"
  dm_info "keep a copy of $sign somewhere safe: without it and its passphrase nothing can be approved"
  [[ ${DM_KIND:-} != machine || ${DM_PEERS:-on} == off ]] ||
    dm_info "other machines can still log in here; to close that: dm peers off"
}

# dm_rekey_line FIELD KEYFILE KIND NAME PUB [PREFIX] — "FIELD PREFIX SIGNATURE", or stop.
dm_rekey_line() {
  local s
  s=$(tr_sign "$2" "$(tr_msg "$3" "$4" "$5")") && [[ -n $s ]] || return 1
  printf '%s %s %s\n' "$1" "$6" "$s"
}

dm_rekey_payload() {
  local old=$1 oldpub=$2 sign=$3 signpub=$4 loginpub=$5 verified=$6 kind name key serial hash list sig
  printf 'login %s\n' "$loginpub"
  dm_rekey_line signer "$old" signer "$DM_NAME" "$signpub" "$signpub" || return 1
  dm_rekey_line client "$sign" client "$DM_NAME" "$loginpub" "$DM_NAME" || return 1
  while read -r kind name key; do
    [[ $kind == host || $name != "$DM_NAME" ]] || continue
    case $kind in
      client | host) dm_rekey_line "$kind" "$sign" "$kind" "$name" "$key" "$name" || return 1 ;;
      signer) dm_rekey_line approver "$sign" signer "$name" "$key" "$name" || return 1 ;;
    esac
  done < <(sort -u <<<"$verified")
  sig=$(tr_sign "$sign" "$(tr_msg revoke "$DM_NAME" "$oldpub")") && [[ -n $sig ]] || return 1
  printf 'revoke %s\n' "$sig"
  list=$(mktemp) || return 1
  cat "$(tr_revoked_file "$(dm_allowed_signers)")" >"$list" 2>/dev/null || true
  printf '%s %s\n' "$DM_NAME" "$oldpub" >>"$list"
  hash=$(tr_rev_hash "$list")
  rm -f "$list"
  read -r serial _ <<<"$(tr_epoch_state "$(dm_allowed_signers)")"
  sig=$(tr_sign "$sign" "$(tr_msg epoch "$((serial + 1))" "$hash")") && [[ -n $sig ]] || return 1
  printf 'epoch %s\n' "$sig"
}

dm_trust_rekey() {
  local login sign old verified payload f
  (($# == 0)) || dm_die "usage: dm trust rekey"
  login=$(dm_trust_key_file)
  sign=$(tr_sign_key_path)
  dm_trust_active || dm_die "this device is not in signed mode (dm trust status)"
  [[ ! -e $sign ]] || dm_die "this device already has a signing key of its own ($sign)"
  if dm_rekey_taken "$sign" "$login"; then
    dm_rekey_finish "$sign" "$login"
    return 0
  fi
  dm_trust_is_approver || dm_die "this device is not an approver (see: dm trust status)"
  old=$(dm_trust_my_pub)
  ssh -n -o ConnectTimeout=6 hub-admin signers 2>/dev/null | grep -xF "$DM_NAME"$'\t'"$old"$'\t'owner >/dev/null ||
    dm_die "only the owner device can do this (or the hub does not answer)"
  verified=$(dm_door_verified) || dm_die "the hub's signed bundle cannot be fetched or does not verify: nothing changed"
  rm -f "$login.next" "$login.next.pub" "$sign.next" "$sign.next.pub"
  dm_info "Choose a passphrase for the signing key. It is asked on every approval, removal and release."
  ssh-keygen -q -t ed25519 -C "devmesh-sign:$DM_NAME" -f "$sign.next" || dm_die "no signing key was made: nothing changed"
  tr_key_locked "$sign.next" || {
    rm -f "$sign.next" "$sign.next.pub"
    dm_die "the signing key needs a passphrase: nothing changed"
  }
  ssh-keygen -q -t ed25519 -N '' -C "devmesh:$DM_NAME" -f "$login.next" || dm_die "could not make the login key: nothing changed"
  for f in "$login" "$sign.next"; do
    tr_sign_unlock "$f" || dm_die "nothing changed"
  done
  payload=$(dm_rekey_payload "$login" "$old" "$sign.next" "$(awk '{print $1 " " $2}' "$sign.next.pub")" \
    "$(awk '{print $1 " " $2}' "$login.next.pub")" "$verified") || dm_die "could not sign: nothing changed"
  if ! printf '%s\n' "$payload" | ssh -o ConnectTimeout=6 hub-admin rekey >/dev/null; then
    # The answer may be what got lost, not the request.
    dm_rekey_taken "$sign" "$login" || dm_die "the hub did not take it: nothing changed (update the hub first: make hub)"
  fi
  dm_rekey_finish "$sign" "$login"
}

# dm peers [on|off] — may the other machines of the mesh log in to this one.
dm_peers() {
  local sub=${1:-status} node
  case $sub in status | on | off) ;; *) dm_die "usage: dm peers [on|off]" ;; esac
  case $(dm_platform) in
    macos)
      node=$(dm_share_dir)/sbin/devmesh-node
      NODE_ETC=$(dirname "$(dm_conf_file)") NODE_STATE=$(dirname "$(dm_conf_file)")/state NODE_SHARE=$(dm_share_dir) "$BASH" "$node" peers "$sub"
      ;;
    linux)
      if [[ $sub == status ]]; then
        printf 'other machines may log in here: %s\n' "$([[ ${DM_PEERS:-on} == off ]] && printf no || printf yes)"
      else
        printf 'Run (root):\n  sudo devmesh-node peers %s\n' "$sub"
      fi
      ;;
    *) dm_die "nobody logs in to a phone or tablet except through its door (dm door)" ;;
  esac
}
