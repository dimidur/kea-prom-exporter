#!/usr/bin/env bash
# A fake sleep: logs its argument to ${FAKE}/sleeps and returns at once.
set -euo pipefail
fake="${FAKE:?FAKE is not set: this fake runs under .github/scripts/test-scripts.sh}"

printf '%s\n' "$*" >>"${fake}/sleeps"
