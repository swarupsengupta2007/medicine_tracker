#!/usr/bin/env bash
set -euo pipefail

svc_user=medtracker
svc_home=/var/lib/medtracker

if [[ $EUID -ne 0 ]]; then
  echo "codex-login: run as root (it switches to $svc_user)" >&2
  exit 1
fi

if ! id "$svc_user" >/dev/null 2>&1; then
  echo "codex-login: user $svc_user does not exist" >&2
  exit 1
fi

as_svc() {
  runuser -u "$svc_user" -- env HOME="$svc_home" CODEX_HOME="$svc_home/.codex" \
    PATH=/usr/local/bin:/usr/bin:/bin codex "$@"
}

if (( $# )); then
  as_svc "$@"
else
  as_svc login --device-auth
  as_svc login status
fi
