#!/usr/bin/env bash
set -euo pipefail
umask 077
# The timer requires the dedicated volume. Explicit paths are for isolated drills.
if [[ $# -eq 0 ]]; then
  mountpoint -q /srv/beike-platform
fi
exec python3 "$(dirname "$0")/backup.py" backup "$@"
