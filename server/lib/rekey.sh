# shellcheck shell=bash
# rekey: the owner device moves its approver role from its login key to a signing key of its own,
# and gets a new login key; the old key is revoked ("dm trust rekey"). As everywhere in trust.sh,
# the hub makes no signature: it checks and stores the ones it is given.
#
# stdin, one field per line:
#   login <pubkey>             the caller's new client key
#   signer <pubkey> <sig>      the new signing key, signed by the OLD key (what devices follow)
#   client|host <name> <sig>   every approval the old key had signed, signed by the new one
#   approver <name> <sig>      the same for the other approvers
#   revoke <sig>, epoch <sig>  the revocation of the old key, signed by the new one
#
# Everything is built in a staging directory and checked there; the live files change only when no
# approval would be lost.
readonly REKEY_MAX_BYTES=262144

# rekey_stage_sig NAME client|host SIG — into the staged registry.
rekey_stage_sig() {
  local name=$1 what=$2 sig=$3 row pub old csig hsig=-
  if ! valid_name "$name" || ! valid_sig "$sig"; then die "invalid $what line"; fi
  row=$(reg_get "$name") || die "no such device: $name"
  pub=$(reg_field "$row" "${what}_pub")
  trust_verify "$sig" "devmesh-$what-v1 $name $pub" >/dev/null || die "$what signature of $name does not verify"
  old=$(reg_field "$row" sig)
  csig=${old%%:*}
  [[ $old == *:* ]] && hsig=${old#*:}
  if [[ $what == client ]]; then csig=$sig; else hsig=$sig; fi
  if [[ $hsig == - ]]; then reg_set_sig "$name" "$csig"; else reg_set_sig "$name" "$csig:$hsig"; fi
}

rekey_stage_approver() {
  local name=$1 sig=$2 pub
  if ! valid_name "$name" || ! valid_sig "$sig"; then die "invalid approver line"; fi
  pub=$(signers_rows | awk -F'\t' -v n="$name" '$1 == n {print $2; exit}')
  [[ -n $pub && $name != "$ADMIN_CALLER" ]] || die "no such approver: $name"
  trust_verify "$sig" "devmesh-signer-v1 $name $pub" >/dev/null || die "approver signature of $name does not verify"
  signers_rows | awk -F'\t' -v OFS='\t' -v n="$name" -v s="$sig" '$1 == n {$3 = s} {print}' | atomic_write "$DEVMESH_SIGNERS" 0644
}

# rekey_check_complete — with the staged approvers, every approval in the staged files verifies.
rekey_check_complete() {
  local name client_pub host_pub sig pub
  while IFS=$'\t' read -r name _ _ _ _ _ _ _ _ client_pub _ host_pub _ _ _ sig; do
    if valid_sig "${sig%%:*}"; then
      trust_verify "${sig%%:*}" "devmesh-client-v1 $name $client_pub" >/dev/null || die "the approval of $name was not signed again"
    fi
    if [[ $sig == *:* ]]; then
      trust_verify "${sig#*:}" "devmesh-host-v1 $name $host_pub" >/dev/null || die "the host key of $name was not signed again"
    fi
  done < <(reg_rows)
  while IFS=$'\t' read -r name pub sig; do
    [[ $name != "$ADMIN_CALLER" ]] || continue
    trust_verify "$sig" "devmesh-signer-v1 $name $pub" >/dev/null || die "the approver $name was not signed again"
  done < <(signers_rows)
}

cmd_rekey() {
  local caller=${ADMIN_CALLER:-} input line field rest login="" signer="" ssig="" rsig="" esig="" row old f
  local stage serial hash who live_registry=$DEVMESH_REGISTRY live_signers=$DEVMESH_SIGNERS live_revoked=$DEVMESH_REVOKED
  local approvals=()
  (($# == 0)) || die "usage: rekey (keys and signatures on stdin)"
  input=$(timeout "${ENROLL_TIMEOUT:-10}" head -c "$REKEY_MAX_BYTES") || true
  ((${#input} < REKEY_MAX_BYTES)) || die "input too large"
  while IFS= read -r line; do
    [[ -n $line ]] || continue
    field=${line%% *}
    rest=${line#* }
    case $field in
      login) login=$rest ;;
      signer) signer=${rest% *} ssig=${rest##* } ;;
      client | host | approver) approvals+=("$line") ;;
      revoke) rsig=$rest ;;
      epoch) esig=$rest ;;
      *) die "unknown field: $field" ;;
    esac
  done <<<"$input"
  valid_ssh_pubkey "$login" && valid_ssh_pubkey "$signer" && [[ $login != "$signer" ]] || die "invalid keys"

  lock_acquire
  row=$(reg_get "$caller") || die "no such device: $caller"
  old=$(reg_field "$row" client_pub)
  signers_rows | grep -xF "$caller"$'\t'"$old"$'\t'owner >/dev/null || die "only the owner can do this, once"
  f=$(reg_column client_pub && reg_column tunnel_pub && reg_column host_pub && signers_rows | cut -f2)
  for line in "$login" "$signer"; do
    ! in_list "$line" <<<"$f" || die "that key is already in use"
    ! key_is_revoked "$line" || die "that key was revoked"
  done
  trust_verify "$ssig" "devmesh-signer-v1 $caller $signer" >/dev/null || die "signer signature does not verify"

  stage=$(mktemp -d "$DEVMESH_ETC/.rekey.XXXXXX")
  cleanup_add "$stage"
  cp "$live_registry" "$stage/registry.tsv"
  revoked_rows >"$stage/revoked.tsv"
  # Two rows for one key: "owner" is the root a joining device takes; the signed one is what the
  # devices that trusted the old key follow.
  {
    printf '%s\t%s\towner\n%s\t%s\t%s\n' "$caller" "$signer" "$caller" "$signer" "$ssig"
    signers_rows | awk -F'\t' -v n="$caller" '$1 != n'
  } >"$stage/signers.tsv"
  # From here every helper reads and writes the staged files (bash scopes these dynamically).
  local DEVMESH_REGISTRY=$stage/registry.tsv DEVMESH_SIGNERS=$stage/signers.tsv DEVMESH_REVOKED=$stage/revoked.tsv
  awk -F'\t' -v OFS='\t' -v n="$caller" -v k="$login" -v i="$(reg_col_index client_pub)" '$1 == n {$i = k} {print}' \
    "$live_registry" >"$DEVMESH_REGISTRY"
  for line in "${approvals[@]}"; do
    read -r field f rest <<<"$line"
    if [[ $field == approver ]]; then rekey_stage_approver "$f" "$rest"; else rekey_stage_sig "$f" "$field" "$rest"; fi
  done
  valid_sig "$(reg_field "$(reg_get "$caller")" sig | cut -d: -f1)" || die "the new login key is not signed"
  rekey_check_complete
  trust_verify "$rsig" "devmesh-revoke-v1 $caller $old" >/dev/null || die "revocation signature does not verify"
  printf '%s\t%s\t%s\n' "$caller" "$old" "$rsig" >>"$DEVMESH_REVOKED"
  serial=$(($(epoch_serial) + 1))
  hash=$(rev_hash)
  who=$(trust_verify "$esig" "devmesh-epoch-v1 $serial $hash") || die "epoch signature does not verify for serial $serial (run dm refresh and retry)"

  chmod 0600 "$stage/registry.tsv"
  chmod 0644 "$stage/signers.tsv" "$stage/revoked.tsv"
  mv -f "$stage/registry.tsv" "$live_registry"
  mv -f "$stage/signers.tsv" "$live_signers"
  mv -f "$stage/revoked.tsv" "$live_revoked"
  DEVMESH_REGISTRY=$live_registry DEVMESH_SIGNERS=$live_signers DEVMESH_REVOKED=$live_revoked
  printf '%s\t%s\t%s\t%s\n' "$serial" "$hash" "$who" "$esig" | atomic_write "$DEVMESH_EPOCH" 0644
  render_all
  audit "rekey: $caller signs with a key of its own, epoch $serial"
  printf 'rekeyed %s (epoch %s)\n' "$caller" "$serial"
}
