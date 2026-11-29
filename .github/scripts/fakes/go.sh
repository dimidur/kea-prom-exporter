#!/usr/bin/env bash
# Fake go for .github/scripts/test-scripts.sh, keeping its state in ${FAKE}.
#
# `go list -m` prints example.com/m. `go test` logs its arguments to
# go-calls, copies go-profile to its -coverprofile path when that exists, and
# exits with the number in go-test-status (default 0).
#
# `go -C <dir> <command>` logs <dir> to go-dirs and runs the command. `go env`
# and `go tool` log the command with the GOOS, GOARCH, GO111MODULE and GOWORK
# they run with to go-env-log. `go env` prints, each on a line of its own, a
# host no test machine is, netbsd for GOHOSTOS and riscv64 for GOHOSTARCH.
# `go tool -n <name>` prints the path of the stand-in
# ${FAKES}/go-tool/<name>.sh, and fails, as go does for a tool it cannot
# build, with the number in go-tool-fails when that exists.
set -euo pipefail
fake="${FAKE:?FAKE is not set: this fake runs under .github/scripts/test-scripts.sh}"

if [[ "$1" == -C ]]; then
	printf '%s\n' "$2" >>"${fake}/go-dirs"
	shift 2
fi
if [[ "$1" == env || "$1" == tool ]]; then
	printf '%s GOOS=%s GOARCH=%s GO111MODULE=%s GOWORK=%s\n' \
		"$1" "${GOOS:-}" "${GOARCH:-}" "${GO111MODULE:-}" "${GOWORK:-}" >>"${fake}/go-env-log"
fi
case "$1" in
list) echo example.com/m ;;
env)
	for key in "${@:2}"; do
		case "${key}" in
		GOHOSTOS) echo netbsd ;;
		GOHOSTARCH) echo riscv64 ;;
		*) ;;
		esac
	done
	;;
tool)
	if [[ -f "${fake}/go-tool-fails" ]]; then
		echo "go: cannot build $3" >&2
		status="$(cat "${fake}/go-tool-fails")"
		exit "${status}"
	fi
	echo "${FAKES:?}/go-tool/$3.sh"
	;;
test)
	printf '%s\n' "$*" >>"${fake}/go-calls"
	for arg in "$@"; do
		if [[ "${arg}" == -coverprofile=* && -f "${fake}/go-profile" ]]; then
			cp "${fake}/go-profile" "${arg#*=}"
		fi
	done
	status=0
	if [[ -f "${fake}/go-test-status" ]]; then
		status="$(cat "${fake}/go-test-status")"
	fi
	exit "${status}"
	;;
*) exit 1 ;;
esac
