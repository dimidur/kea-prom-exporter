#!/usr/bin/env bats
# Tests for .github/scripts/commit-floors.sh.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

script="${BATS_TEST_DIRNAME:?}/../commit-floors.sh"

# The baseline committed at the measured commit, in a checkout of it.
committed() {
	mkdir -p "${FAKE}/repo"
	jq -n "$1" >"${FAKE}/repo/coverage-baseline.json"
}

# The floors the test job updated.
updated() {
	printf '%s\n' "$1" >"${FAKE}/floors.json"
}

# Runs the script on the measured commit abc.
commit_floors() {
	run --separate-stderr "${script}" abc "${FAKE}/floors.json" \
		"${FAKE}/repo/coverage-baseline.json"
}

old='{cap: 90, buffer: 2, files: {"a.go": {statements: 70}}, totals: {statements: 70}}'
new='{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'

@test "commit-floors: commits on main at the measured commit" {
	# The floors land on main on top of the commit they were measured on, with
	# the skip marker, so they start no run of their own.

	# Arrange
	committed "${old}"
	updated "${new}"

	# Act
	commit_floors

	# Assert
	assert_success
	assert_requests 1
	assert_input '"\(.branch.branchName) \(.expectedHeadOid)"' '"main abc"'
	assert_input '.fileChanges.additions[0].path' '"coverage-baseline.json"'
	assert_input .message.headline '"ci: update the coverage floors [skip ci]"'
}

@test "commit-floors: a new file's floor and a gone file's dropped one pass" {
	# Onboarding and pruning are the ratchet's own changes.

	# Arrange
	committed '{cap: 90, buffer: 2, files: {"gone.go": {statements: 90}}, totals: {statements: 70}}'
	: >"${FAKE}/repo/new.go"
	updated '{"cap":90,"buffer":2,"files":{"new.go":{"statements":80}},"totals":{"statements":70}}'

	# Act
	commit_floors

	# Assert
	assert_success
	assert_requests 1
}

# Checks that floors $1, which break the ratchet's rule, are refused, not
# committed.
assert_floors_refused() {
	echo "# updated [$1]"
	# Arrange
	fresh
	committed "${old}"
	updated "$1"

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_requests 0
	assert_output "::error::the updated floors do not keep the ratchet's rule; nothing committed"
}

@test "commit-floors: floors that break the ratchet's rule are not committed" {
	# They come from a job that runs the tests' dependencies, which could
	# write anything there; main must never get lower, malformed or
	# reconfigured floors from it.
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":0}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":69}}'
	assert_floors_refused '{"cap":100,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":5,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"minimum":50,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"tolerance":50,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"exempt":["a.go"],"files":{},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":101}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":101}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":null}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"b.go":{"statements":-1}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":"73"}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":73},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":[],"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":[]}'
	assert_floors_refused '[]'
	assert_floors_refused 'not json'
}

@test "commit-floors: floors the ratchet would never write are not committed" {
	# The bot holds the job's floors to the ratchet's own rule, so floors the
	# ratchet could not have written are refused, even where each number
	# looks harmless. A file of several documents is judged as a whole.
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"branches":73}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":91}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73},"b.go":{"statements":79}},"totals":{"statements":73}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":70}},"totals":{"statements":70}}'
	assert_floors_refused '{"cap":90,"buffer":2,"files":{"a.go":{"statements":0}},"totals":{"statements":0}}
{"cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'
}

@test "commit-floors: a file's floors are not added while it does not exist" {
	# The ratchet gives a floor only to a file the run measured, which exists;
	# a floor for any other would fail every check until a sync drops it.

	# Arrange
	committed "${old}"
	updated '{"cap":90,"buffer":2,"files":{"a.go":{"statements":73},"ghost.go":{"statements":80}},"totals":{"statements":73}}'

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_requests 0
	assert_output "::error::the updated floors add ghost.go, which does not exist; nothing committed"
}

@test "commit-floors: floors that keep the committed minimum pass" {
	# The baseline as the ratchet writes it, with all three settings.

	# Arrange
	committed '{cap: 95, buffer: 2, minimum: 80, files: {"a.go": {statements: 80}}, totals: {statements: 80}}'
	updated '{"buffer":2,"cap":95,"files":{"a.go":{"statements":85}},"minimum":80,"totals":{"statements":85}}'

	# Act
	commit_floors

	# Assert
	assert_success
	assert_requests 1
}

@test "commit-floors: a key the bot does not know passes while unchanged" {
	# Every key but the floors is held as it was, not only the settings the
	# bot knows of today.

	# Arrange
	committed '{note: "kept", cap: 90, buffer: 2, files: {"a.go": {statements: 70}}, totals: {statements: 70}}'
	updated '{"note":"kept","cap":90,"buffer":2,"files":{"a.go":{"statements":73}},"totals":{"statements":73}}'

	# Act
	commit_floors

	# Assert
	assert_success
	assert_requests 1
}

@test "commit-floors: floors that lower the minimum are not committed" {
	# A lower minimum would let a new file in with less coverage, even though
	# every recorded floor stays where it was.

	# Arrange
	committed '{cap: 95, buffer: 2, minimum: 90, files: {"a.go": {statements: 90}}, totals: {statements: 90}}'
	updated '{"buffer":2,"cap":95,"files":{"a.go":{"statements":90}},"minimum":80,"totals":{"statements":90}}'

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_requests 0
	assert_output "::error::the updated floors do not keep the ratchet's rule; nothing committed"
}

@test "commit-floors: a file's floors are not dropped while it exists" {
	# Dropping a floor is pruning only for a file that is gone; otherwise it
	# removes the file's protection.

	# Arrange
	committed "${old}"
	: >"${FAKE}/repo/a.go"
	updated '{"cap":90,"buffer":2,"files":{},"totals":{"statements":73}}'

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_requests 0
	assert_output "::error::the updated floors drop a.go, which still exists; nothing committed"
}

@test "commit-floors: main having moved on passes, and says why" {
	# A merge during the run makes GitHub refuse the commit; that merge's own
	# run updates the floors, so this one passes. The notice must be the whole
	# of stdout, on a line of its own, or the runner does not read it.

	# Arrange
	committed "${old}"
	updated "${new}"
	printf '1\n' >"${FAKE}/graphql-statuses"
	echo '{"sha":"newer"}' >"${FAKE}/repos_owner_repo_commits_main"

	# Act
	commit_floors

	# Assert
	assert_success
	assert_output "::notice::main moved on during this run; its next run updates the floors"
}

@test "commit-floors: a refusal with main in place fails" {
	# A refusal with main still at the measured commit is a fault (a ruleset, a
	# token), and passing would leave the floors stale with nothing to show.

	# Arrange
	committed "${old}"
	updated "${new}"
	printf '1\n' >"${FAKE}/graphql-statuses"
	echo '{"sha":"abc"}' >"${FAKE}/repos_owner_repo_commits_main"

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_output "::error::main refused the updated floors without having moved on"
}

@test "commit-floors: a refusal with main unreadable fails" {
	# After a refusal, not knowing whether main moved is no reason to pass.

	# Arrange
	committed "${old}"
	updated "${new}"
	printf '1\n' >"${FAKE}/graphql-statuses"

	# Act
	commit_floors

	# Assert
	assert_failure 1
	assert_output "::error::main refused the updated floors, and cannot be read to say why"
}

@test "commit-floors: usage error" {
	# Without the committed baseline there is nothing to check the floors
	# against.

	# Arrange
	committed "${old}"
	updated "${new}"

	# Act
	run --separate-stderr "${script}" abc "${FAKE}/floors.json"

	# Assert
	assert_failure 2
	assert_requests 0
}

@test "commit-floors: fails without GITHUB_REPOSITORY" {
	# Without GITHUB_REPOSITORY, a refusal could not be told from main having
	# moved on.

	# Arrange
	committed "${old}"
	updated "${new}"

	# Act
	run --separate-stderr env -u GITHUB_REPOSITORY "${script}" abc "${FAKE}/floors.json" \
		"${FAKE}/repo/coverage-baseline.json"

	# Assert
	assert_failure 1
	assert_requests 0
	assert_stderr --partial "GITHUB_REPOSITORY is not set"
}
