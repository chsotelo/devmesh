# shellcheck shell=bash
# Enrollment of an Android tablet/phone in Termux. No root: everything lives in $HOME/$PREFIX.
# The WireGuard tunnel itself runs in the official WireGuard app (imported from a file).

# shellcheck source=bootstrap_common.sh
source "$DM_DIST_DIR/lib/bootstrap_common.sh"

TX_PREFIX=${PREFIX:-/data/data/com.termux/files/usr}
TX_CONF_DIR=${TX_CONF_DIR:-$HOME/.config/devmesh}
TX_DOWNLOADS=${TX_DOWNLOADS:-$HOME/storage/downloads}
readonly TX_MTU=1280

# A fresh Termux upgrades its base packages first, and dpkg may ask whether to replace a
# config file. That question used to hide behind ">/dev/null" and the join looked stuck: the
# output stays visible and existing config files are kept without asking.
termux_pkg_install() {
  bs_log "installing packages (a fresh Termux updates itself first: this can take a few minutes)"
  DEBIAN_FRONTEND=noninteractive pkg install -y -o Dpkg::Options::=--force-confdef \
    -o Dpkg::Options::=--force-confold openssh mosh fzf tmux wireguard-tools tar coreutils </dev/null
}

termux_keys() {
  install -d -m 0700 "$HOME/.ssh" "$TX_CONF_DIR"
  bs_wg_key "$TX_CONF_DIR/wg.key"
  bs_ssh_keygen "$HOME/.ssh/id_devmesh" "devmesh:$DM_NAME"
  bs_hub_known_hosts >"$HOME/.ssh/devmesh_known_hosts"
}

termux_enroll_fields() {
  printf 'wg %s\n' "$(wg pubkey <"$TX_CONF_DIR/wg.key")"
  printf 'client %s\n' "$(bs_pub_bare "$HOME/.ssh/id_devmesh.pub")"
  printf 'os android\n'
}

termux_install_client() {
  local share="$TX_PREFIX/share/devmesh"
  rm -rf "${share:?}/lib" "${share:?}/shell" "${share:?}/tmux"
  bs_remove_legacy "$share"
  install -d "$share" "$TX_PREFIX/bin"
  cp -R "$DM_DIST_DIR/lib" "$DM_DIST_DIR/shell" "$DM_DIST_DIR/tmux" "$share/"
  bs_install_ui "$share"
  install -m 0755 "$DM_DIST_DIR/bin/dm" "$TX_PREFIX/bin/dm"
  printf '%s\n' "$DM_VERSION" >"$share/VERSION"
  bs_ensure_line "$HOME/.bashrc" "[ -r $share/shell/devmesh.sh ] && . $share/shell/devmesh.sh"
  termux_extra_keys
  termux_sweep_wg_conf
  termux_ui_start
}

# Android has no service manager for Termux, so the web panel (dm ui) is started from the two
# places that exist: every new Termux shell (shell/devmesh.sh) and, where the Termux:Boot app is
# installed, the device's boot. After an install or update the running panel is replaced now.
# Android's share sheet: "Share > Termux" hands a file to ~/bin/termux-file-editor, and a link
# or a text to ~/bin/termux-url-opener. devmesh puts its own there, so that what is shared opens
# the panel ready to be sent to a machine (dm share). A script the user wrote is never touched.
# Any app can share, so what arrives is never an option ("--"), and a text is only ever text
# (--text): one that happens to name a file on this device does not put that file in the outbox.
termux_share_hooks() {
  local f how mark='# Written by devmesh (dm share). Delete this file to turn it off.'
  for f in termux-file-editor termux-url-opener; do
    how="--"
    [[ $f == termux-url-opener ]] && how="--text --"
    f="$HOME/bin/$f"
    if [[ -e $f ]] && ! grep -qF '# Written by devmesh (dm share)' "$f" 2>/dev/null; then continue; fi
    if [[ ! -x $TX_PREFIX/share/devmesh/libexec/dm-ui ]]; then
      rm -f "$f"
      continue
    fi
    install -d "$HOME/bin"
    printf '#!%s/bin/sh\n%s\nexec %s/bin/dm share %s "$@"\n' "$TX_PREFIX" "$mark" "$TX_PREFIX" "$how" >"$f"
    chmod 0700 "$f"
  done
}

termux_ui_start() {
  local boot="$HOME/.termux/boot"
  termux_share_hooks
  [[ -x $TX_PREFIX/share/devmesh/libexec/dm-ui ]] || {
    rm -f "$boot/devmesh-ui"
    return 0
  }
  install -d "$boot"
  printf '#!%s/bin/sh\n# Written by devmesh: the web panel starts with the device (Termux:Boot).\nexec %s/bin/dm ui start\n' \
    "$TX_PREFIX" "$TX_PREFIX" >"$boot/devmesh-ui"
  chmod 0700 "$boot/devmesh-ui"
  "$TX_PREFIX/bin/dm" ui stop >/dev/null 2>&1 || true
  "$TX_PREFIX/bin/dm" ui start >/dev/null 2>&1 || true
}

# A join that Android killed during the WireGuard import (SIGKILL skips the EXIT trap) leaves
# the config, private key included, in shared storage. Every install and dm update removes it.
termux_sweep_wg_conf() {
  local f
  [[ -d $TX_DOWNLOADS ]] || return 0
  for f in "$TX_DOWNLOADS"/devmesh-*.conf; do
    [[ -f $f ]] || continue
    grep -q '^PrivateKey' "$f" 2>/dev/null || continue
    rm -f "$f" && bs_log "removed a leftover $f (it held this device's WireGuard key)"
  done
}

# Touch-friendly keys row for Claude/Codex TUIs (Esc, Ctrl, Tab, arrows, paging). Only added
# when the user has no extra-keys line of their own; an existing one is never modified.
termux_extra_keys() {
  local props="$HOME/.termux/termux.properties"
  local row="extra-keys = [['ESC','/','-','|','HOME','UP','END','PGUP'],['TAB','CTRL','ALT','LEFT','DOWN','RIGHT','PGDN','ENTER']]"
  if [[ -f $props ]] && grep -Eq '^[[:space:]]*extra-keys[[:space:]]*=' "$props"; then
    # Said once, not on every "dm update".
    if [[ ! -e $HOME/.termux/.devmesh-extra-keys-noted ]]; then
      bs_log "$props already sets extra-keys; to add devmesh's row, replace that line with: $row"
      : >"$HOME/.termux/.devmesh-extra-keys-noted"
    fi
    return 0
  fi
  install -d "$HOME/.termux"
  # Keep the appended line on its own line when the existing file lacks a final newline.
  if [[ -s $props && -n $(tail -c 1 "$props") ]]; then
    printf '\n' >>"$props"
  fi
  printf '%s\n' "$row" >>"$props"
  if command -v termux-reload-settings >/dev/null; then
    termux-reload-settings || true
  fi
}

# The WireGuard app imports a .conf from shared storage; the file holds this device's
# private key, so it is deleted right after the user confirms the import.
termux_wireguard_import() {
  local file="$TX_DOWNLOADS/devmesh-$DM_NAME.conf"
  if [[ ! -d $TX_DOWNLOADS ]]; then
    bs_log "allow storage access in the Android prompt"
    termux-setup-storage || true
    local _
    for _ in $(seq 1 30); do
      [[ -d $TX_DOWNLOADS ]] && break
      sleep 1
    done
    [[ -d $TX_DOWNLOADS ]] || bs_die "no access to shared storage (run termux-setup-storage)"
  fi
  # Holds this device's private key: removed on any exit, including Ctrl-C / EOF. Keeps
  # the bootstrap's own cleanup of its work dir (throwaway key) in the same trap.
  # shellcheck disable=SC2064 # expand now
  trap "rm -f '$file'; rm -rf '${dm_work:-/nonexistent}'" EXIT
  (umask 077 && bs_wg_conf "$(cat "$TX_CONF_DIR/wg.key")" "$TX_MTU" >"$file")
  printf '\nOpen the WireGuard app → + → "Import from file or archive" → Download/%s\n' "${file##*/}"
  printf 'Turn the tunnel on, then press Enter here to delete the file... '
  # From the terminal: stdin may be the pipe that delivered this script.
  read -r _ </dev/tty || true
  rm -f "$file"
  # shellcheck disable=SC2064
  trap "rm -rf '${dm_work:-/nonexistent}'" EXIT
  bs_log "removed $file"
}

bootstrap_main() {
  bs_require_env
  # Installed files must be world-readable; secrets are created with explicit modes.
  umask 022
  [[ -n ${TERMUX_VERSION:-} || -d /data/data/com.termux ]] || bs_die "this bootstrap is for Termux"
  termux_pkg_install
  termux_keys
  bs_trust_setup "$TX_CONF_DIR/allowed_signers" "$HOME/.ssh/id_devmesh.pub"
  if bs_already_enrolled "$TX_CONF_DIR/node.conf"; then
    bs_log "already enrolled as $DM_NAME; re-applying local config"
  else
    bs_enroll "$HOME/.ssh/devmesh_known_hosts" < <(termux_enroll_fields)
    bs_node_conf >"$TX_CONF_DIR/node.conf"
  fi
  bs_node_conf >"$TX_CONF_DIR/node.conf"
  termux_install_client
  bs_ensure_include "$HOME/.ssh/config"
  bs_ssh_bootstrap_config >"$HOME/.ssh/config.d/devmesh"
  termux_wireguard_import
  dm refresh || bs_log "dm refresh failed; run it again once WireGuard is on"
  printf '\n\033[32m%s ✓\033[0m  wg %s · run "dm" to see every machine\n' "$DM_NAME" "$DM_IP"
  bs_approve_hint "$HOME/.ssh/id_devmesh.pub"
}
