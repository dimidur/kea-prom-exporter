#!/usr/bin/env bash
# Stand-in for .githooks/commit-msg, which tests/check-pr-commits.bats puts
# beside a copy of check-pr-commits.sh; it is kept off PATH.
#
# It logs the first line of each message file it is given to
# ${FAKE}/hook-messages, exits with the number in ${FAKE}/hook-status when
# that exists, and otherwise rejects a message holding REJECT anywhere.
set -euo pipefail
fake="${FAKE:?FAKE is not set: this fake runs under .github/scripts/test-scripts.sh}"

subject="$(head -n 1 "$1")"
printf '%s\n' "${subject}" >>"${fake}/hook-messages"
if [[ -f "${fake}/hook-status" ]]; then
	status="$(cat "${fake}/hook-status")"
	exit "${status}"
fi
if grep -q REJECT "$1"; then
	exit 1
fi
