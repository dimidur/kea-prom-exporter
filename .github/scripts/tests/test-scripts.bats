#!/usr/bin/env bats
# Tests for .github/scripts/test-scripts.sh, with the pinned tools already
# where it fetches them to, and a bats there that logs how it is run.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

script="$(CDPATH='' cd -- "${BATS_TEST_DIRNAME:?}/.." && pwd)/test-scripts.sh"
tests="$(dirname "${script}")/tests"

# The commit a pin in the script names.
pinned() {
	sed -n "s/^$1=[^@]*@//p" "${script}"
}

# Puts the pinned tools where the script fetches them to, so that it fetches
# nothing, with a bats that logs its arguments to bats-calls and its
# BATS_LIB_PATH to bats-lib-path, and exits with the number in bats-status.
# git fails, so that a fetch fails at once instead of reaching the network.
fetched() {
	local core support assert
	mkdir -p "${FAKE}/no-git"
	printf '#!/usr/bin/env bash\necho "git: no fetching in these tests" >&2\nexit 1\n' >"${FAKE}/no-git/git"
	chmod +x "${FAKE}/no-git/git"
	export PATH="${FAKE}/no-git:${PATH}"
	core="$(pinned bats_core)"
	support="$(pinned bats_support)"
	assert="$(pinned bats_assert)"
	tools="${XDG_CACHE_HOME}/kea-prom-exporter/bats-${core}-${support}-${assert}"
	mkdir -p "${tools}/bats-core/bin" "${tools}/bats-support" "${tools}/bats-assert"
	cat >"${tools}/bats-core/bin/bats" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${FAKE}/bats-calls"
printf '%s\n' "${BATS_LIB_PATH}" >>"${FAKE}/bats-lib-path"
exit "$(cat "${FAKE}/bats-status" 2>/dev/null || echo 0)"
EOF
	chmod +x "${tools}/bats-core/bin/bats"
}

@test "test-scripts: with no arguments, runs the script tests under the pinned libraries" {
	# Arrange
	fetched

	# Act
	run --separate-stderr "${script}"

	# Assert
	assert_success
	assert_logged bats-calls "${tests}"
	assert_logged bats-lib-path "${tools}"
}

@test "test-scripts: arguments go to bats as they are, in place of the script tests" {
	# Arrange
	fetched

	# Act
	run --separate-stderr "${script}" --filter usage "${tests}/commitlint"

	# Assert
	assert_success
	assert_logged bats-calls "--filter usage ${tests}/commitlint"
}

@test "test-scripts: exits with bats's status" {
	# Arrange
	fetched
	echo 3 >"${FAKE}/bats-status"

	# Act
	run --separate-stderr "${script}"

	# Assert
	assert_failure 3
}
