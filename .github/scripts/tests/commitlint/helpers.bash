# shellcheck shell=bash
# Shared by the commitlint tests, which run .githooks/commit-msg with the real
# go and the commitlint that tools/go.mod pins; go builds it on first use,
# which needs the network. Each test starts outside any repository.

bats_require_minimum_version 1.5.0
bats_load_library bats-support
bats_load_library bats-assert
# shellcheck source-path=SCRIPTDIR source=../git.bash
source "${BATS_TEST_DIRNAME:?}/../git.bash"

setup() {
	cd "${BATS_TEST_TMPDIR:?}" || return
}
