# shellcheck shell=sh
# devmesh shell integration (bash/zsh). Sourced from ~/.bashrc / ~/.zshrc.
# Terminals that every device can see are Herdr's job now: this only adds a shortcut.

case $- in *i*) ;; *) return 0 ;; esac

alias m='dm go'

# Phones and tablets (Termux) have no service manager: the web panel is started with the first
# shell and stays up while Termux does. "dm ui start" does nothing when it is already running.
if [ -n "${TERMUX_VERSION:-}" ] && command -v dm >/dev/null 2>&1; then
  (dm ui start >/dev/null 2>&1 &)
fi
