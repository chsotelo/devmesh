#!/usr/bin/env bash
# Build the client bundle the hub will serve to "dm update" and sign it with this machine's
# devmesh key: dist/dist.tgz + dist/dist.sig (signature of "devmesh-bundle-v1 <version> <sha256>").
# Devices verify it against their allowed_signers, so a compromised hub cannot ship code.
# Without an approver key here the directory is left empty and the hub serves an unsigned bundle.
# Usage: scripts/sign-dist.sh OUTDIR
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
out=${1:?usage: sign-dist.sh OUTDIR}
# shellcheck source=../client/lib/trust_common.sh
source "$root/client/lib/trust_common.sh"
key=$(tr_sign_key_file)

rm -rf "$out"
mkdir -p "$out"
allowed=""
for f in "${DM_ALLOWED_SIGNERS:-/nonexistent}" "$HOME/.config/devmesh/allowed_signers" /etc/devmesh/allowed_signers; do
  [[ -s $f ]] && allowed=$f && break
done
if [[ ! -r $key.pub || -z $allowed ]] ||
  ! grep -qxF -- "$(awk '{print $1 " " $2}' "$key.pub")" <<<"$(awk '{print $3 " " $4}' "$allowed")"; then
  echo "sign-dist: this machine is not an approver; the client bundle will be served unsigned" >&2
  exit 0
fi
tr_sign_unlock "$key"
version=$(tr -d '[:space:]' <"$root/VERSION")
# --no-xattrs: GNU tar warns once per file about the attributes macOS adds.
COPYFILE_DISABLE=1 tar --no-xattrs -C "$root" -czf "$out/dist.tgz" client VERSION
sig=$(tr_sign "$key" "$(tr_msg bundle "$version" "$(tr_sha256 "$out/dist.tgz")")")
[[ -n $sig ]] || {
  echo "sign-dist: signing failed" >&2
  exit 1
}
printf '%s\n' "$sig" >"$out/dist.sig"
echo "sign-dist: signed client bundle $version"
