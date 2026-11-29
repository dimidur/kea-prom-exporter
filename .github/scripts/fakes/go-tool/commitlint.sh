#!/usr/bin/env bash
# Stand-in for commitlint, whose path the fake go prints for `go tool -n
# commitlint`; it is kept off PATH, so only a hook that runs what go names
# reaches it.
#
# It logs its arguments to ${FAKE}/commitlint-calls, the first line of the
# --message file to ${FAKE}/commitlint-messages, and whether its stdin is a
# character device, which alone the real one does not read in preference to
# --message, to ${FAKE}/commitlint-stdin. It rejects a message holding REJECT
# anywhere.
set -euo pipefail
fake="${FAKE:?FAKE is not set: this fake runs under .github/scripts/test-scripts.sh}"

printf '%s\n' "$*" >>"${fake}/commitlint-calls"
if [[ -c /dev/stdin ]]; then
	echo "character device" >>"${fake}/commitlint-stdin"
else
	echo "read instead" >>"${fake}/commitlint-stdin"
fi
file=""
previous=""
for arg in "$@"; do
	if [[ "${previous}" == --message ]]; then
		file="${arg}"
	fi
	previous="${arg}"
done
subject="$(head -n 1 "${file}")"
printf '%s\n' "${subject}" >>"${fake}/commitlint-messages"
if grep -q REJECT "${file}"; then
	echo "  rejected" >&2
	exit 1
fi
