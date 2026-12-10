#!/usr/bin/env bats
# Tests for .github/scripts/coverage-ratchet.sh.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

# A copy of the ratchet and its rules in a repository of its own, since it
# reads and writes the baseline at the root of the checkout it sits in. Sets
# ratchet and baseline.
ratchet_repo() {
	mkdir -p "${FAKE}/repo/.github/scripts"
	cp "${BATS_TEST_DIRNAME:?}/../coverage-ratchet.sh" "${BATS_TEST_DIRNAME:?}/../ratchet.jq" \
		"${FAKE}/repo/.github/scripts/"
	ratchet="${FAKE}/repo/.github/scripts/coverage-ratchet.sh"
	baseline="${FAKE}/repo/coverage-baseline.json"
}

# The profile the tests left, from `file:block statements count` lines in the
# module.
profile() {
	{
		echo "mode: set"
		if (($#)); then
			printf 'example.com/m/%s\n' "$@"
		fi
	} >"${FAKE}/repo/coverage.out"
}

# a.go at 75 % (3 of 4 statements), b.go at 100 % (2 of 2): 5 of 6 in total.
two_files() {
	profile "a.go:1.1,2.2 3 1" "a.go:3.1,4.2 1 0" "b.go:1.1,2.2 2 5"
}

# Writes the baseline jq builds from the expression $1.
floors() {
	jq -n "$1" >"${baseline}"
}

# A run of the tests that covers a.go fully, for the fake go to leave.
fresh_profile() {
	printf 'mode: set\nexample.com/m/a.go:1.1,2.2 1 1\n' >"${FAKE}/go-profile"
}

# The line check prints before what sync would change.
out_of_step="  the baseline is not in step with the files of this run; commit what coverage-ratchet.sh sync writes:"

@test "ratchet total: covered over all statements" {
	# The figure the badge shows, to 2 decimals.

	# Arrange
	ratchet_repo
	two_files

	# Act
	run --separate-stderr "${ratchet}" total --reuse

	# Assert
	assert_success
	assert_output 83.33
}

@test "ratchet total: from RATCHET_PROFILE" {
	# RATCHET_PROFILE points the ratchet at a profile written elsewhere.

	# Arrange
	ratchet_repo
	printf 'mode: set\nexample.com/m/a.go:1.1,2.2 1 0\nexample.com/m/a.go:3.1,4.2 1 1\n' \
		>"${FAKE}/elsewhere.out"

	# Act
	run --separate-stderr env RATCHET_PROFILE="${FAKE}/elsewhere.out" "${ratchet}" total --reuse

	# Assert
	assert_success
	assert_output 50
}

@test "ratchet total: a duplicated block counts once" {
	# go test lists a block once per package that runs it, so a block counts
	# once, and as covered if any entry has a hit.

	# Arrange
	ratchet_repo
	profile "a.go:1.1,2.2 2 0" "a.go:1.1,2.2 2 1" "a.go:3.1,4.2 2 0"

	# Act
	run --separate-stderr "${ratchet}" total --reuse

	# Assert
	assert_success
	assert_output 50
}

@test "ratchet total: reads no baseline" {
	# The badge only measures, so a baseline broken mid-edit cannot stop it.

	# Arrange
	ratchet_repo
	two_files
	printf '{"cap":' >"${baseline}"

	# Act
	run --separate-stderr "${ratchet}" total --reuse

	# Assert
	assert_success
	assert_output 83.33
}

@test "ratchet seed: a file outside the module keeps its full path" {
	# So it cannot collide with one of the module's own.

	# Arrange
	ratchet_repo
	printf 'mode: set\nother.org/x/c.go:1.1,2.2 1 1\n' >"${FAKE}/repo/coverage.out"

	# Act
	run --separate-stderr "${ratchet}" seed --reuse

	# Assert
	assert_success
	assert_json "${baseline}" '.files | keys' '["other.org/x/c.go"]'
}

@test "ratchet check: coverage at its floors passes" {
	# And says the total.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 75}, "b.go": {statements: 90}},
		totals: {statements: 83}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_success
	assert_output "coverage ratchet OK total statements 83.33% (floors held)"
}

@test "ratchet: a bare run checks, and writes nothing" {
	# A bare run is what CONTRIBUTING suggests for checking locally.

	# Arrange
	ratchet_repo
	fresh_profile
	floors '{cap: 90, buffer: 2, minimum: 90, files: {"a.go": {statements: 90}}, totals: {statements: 90}}'
	cp "${baseline}" "${FAKE}/before.json"

	# Act
	run --separate-stderr "${ratchet}"

	# Assert
	assert_success
	assert_output "coverage ratchet OK total statements 100% (floors held)"
	assert_unchanged "${FAKE}/before.json" "${baseline}"
}

# Checks whether a.go, covered at 75 %, passes check against a floor of $1:
# $2 is passes or fails.
assert_check_against_floor() {
	echo "# check of 75 against a floor of $1"
	# Arrange
	fresh
	ratchet_repo
	two_files
	floors "{cap: 90, buffer: 2, minimum: 0, files: {\"a.go\": {statements: $1}, \"b.go\": {statements: 90}},
		totals: {statements: 0}}"

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	if [[ "$2" == passes ]]; then
		assert_success
	else
		assert_failure 1
	fi
}

@test "ratchet check: up to 0.05 points under a floor is rounding" {
	# Not a lost test.
	assert_check_against_floor 75 passes
	assert_check_against_floor 75.05 passes
	assert_check_against_floor 75.06 fails
}

@test "ratchet check: a file below its floor fails" {
	# Even when the total holds: a file losing its tests is what the floors
	# are for.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 80}, "b.go": {statements: 90}},
		totals: {statements: 0}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output $'coverage ratchet FAILED:\n  a.go statements 75% < required 80%'
}

@test "ratchet check: a total below its floor fails" {
	# The total has a floor of its own.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 73}, "b.go": {statements: 90}},
		totals: {statements: 85}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output $'coverage ratchet FAILED:\n  TOTAL statements 83.33% < required 85%'
}

@test "ratchet check: a baseline out of step with the run fails, and stays as it is" {
	# A change that adds or removes a file carries the baseline sync writes
	# for it, so the floors are never of files that no longer exist and no
	# file goes unguarded until main updates them. The check only says so.

	# Arrange
	ratchet_repo
	profile "new.go:1.1,2.2 3 1" "new.go:3.1,4.2 1 0" "a.go:1.1,2.2 3 1"
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 90}, "gone.go": {statements: 90}},
		totals: {statements: 0}}'
	cp "${baseline}" "${FAKE}/before.json"

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output "coverage ratchet FAILED:
${out_of_step}
    onboard new.go statements -> 73%
    prune gone.go"
	assert_unchanged "${FAKE}/before.json" "${baseline}"
}

@test "ratchet sync: the baseline gets the files of the run, and loses the gone ones" {
	# What check asks for: a new file's floor, and a gone file's dropped.

	# Arrange
	ratchet_repo
	profile "new.go:1.1,2.2 3 1" "new.go:3.1,4.2 1 0" "a.go:1.1,2.2 3 1"
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 90}, "gone.go": {statements: 90}},
		totals: {statements: 0}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" .files '{"a.go":{"statements":90},"new.go":{"statements":73}}'
	assert_stderr $'coverage ratchet synced the baseline with the files of this run:\n  onboard new.go statements -> 73%\n  prune gone.go'
}

@test "ratchet sync: a file with no statements keeps its floor while it exists" {
	# Go leaves a file with no statements out of the profile; it still exists,
	# so its floor stays, as the bot that commits the floors requires.

	# Arrange
	ratchet_repo
	two_files
	: >"${FAKE}/repo/consts.go"
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 73}, "b.go": {statements: 90},
		"consts.go": {statements: 90}}, totals: {statements: 81.33}}'
	cp "${baseline}" "${FAKE}/before.json"

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_stderr "coverage ratchet: the baseline is in step with the files of this run"
	assert_unchanged "${FAKE}/before.json" "${baseline}"
}

@test "ratchet check: a file below the minimum fails whatever its floor" {
	# A file whose recorded floor is lower than the minimum is held to the
	# minimum, and the floor is out of step until sync lifts it.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 80, files: {"a.go": {statements: 70}, "b.go": {statements: 90}},
		totals: {statements: 80}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output "coverage ratchet FAILED:
${out_of_step}
    lift a.go statements 70% -> 80%
  a.go statements 75% < required 80%"
}

@test "ratchet sync: a floor below the minimum is lifted to it" {
	# The minimum holds whatever a floor says, so the baseline says so too,
	# rather than keeping a floor no check applies.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 70, files: {"a.go": {statements: 50}, "b.go": {statements: 90}},
		totals: {statements: 60}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" '{files, totals}' \
		'{"files":{"a.go":{"statements":70},"b.go":{"statements":90}},"totals":{"statements":70}}'
	assert_stderr $'coverage ratchet synced the baseline with the files of this run:\n  lift a.go statements 50% -> 70%\n  lift TOTAL statements 60% -> 70%'
}

@test "ratchet check: an exempt file is held to no floor" {
	# An application root holds wiring and no logic, so it is exempt rather
	# than given a seam built only for its test; the total still counts it.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 95, buffer: 2, minimum: 80, exempt: ["a.go"], files: {"b.go": {statements: 95}},
		totals: {statements: 81.33}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_success
	assert_output "coverage ratchet OK total statements 83.33% (floors held)"
}

@test "ratchet sync: an exempt file's floor is dropped and none is given" {
	# Exempting a file takes its floor away in the same change, so the
	# baseline never holds a floor no check applies.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 95, buffer: 2, minimum: 80, exempt: ["a.go"], files: {"a.go": {statements: 80},
		"b.go": {statements: 95}}, totals: {statements: 81.33}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" .files '{"b.go":{"statements":95}}'
	assert_stderr $'coverage ratchet synced the baseline with the files of this run:\n  exempt a.go'
}

@test "ratchet sync: a floor above the cap is lowered to it" {
	# The cap holds for every floor, not only for those the ratchet raised,
	# so lowering the cap takes effect, and a floor written by hand above it
	# is out of step.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 73}, "b.go": {statements: 100}},
		totals: {statements: 81.33}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" '.files["b.go"]' '{"statements":90}'
	assert_stderr $'coverage ratchet synced the baseline with the files of this run:\n  cap b.go statements 100% -> 90%'
}

# Checks that mode $1 fails on a baseline that is not there, or is not one
# JSON object, given as $2: the baseline's contents or "absent".
assert_unreadable_baseline_refused() {
	echo "# ratchet $1 with a baseline of [$2]"
	# Arrange
	fresh
	ratchet_repo
	two_files
	if [[ "$2" != absent ]]; then
		printf '%s' "$2" >"${baseline}"
	fi

	# Act
	run --separate-stderr "${ratchet}" "$1" --reuse

	# Assert
	assert_failure 4
	assert_stderr --regexp '^\[ratchet\] ERROR: .*coverage-baseline\.json'
}

@test "ratchet: a mode that reads the baseline fails on one it cannot read" {
	# With a status and a message of its own, not a usage error or a jq
	# error, so the fix is plain: seed makes a baseline, and a broken one is
	# repaired by hand.
	assert_unreadable_baseline_refused check absent
	assert_unreadable_baseline_refused sync absent
	assert_unreadable_baseline_refused bump absent
	assert_unreadable_baseline_refused check '{"cap":'
	assert_unreadable_baseline_refused sync '{"cap":90} {"cap":90}'
	assert_unreadable_baseline_refused bump '[]'
	assert_unreadable_baseline_refused seed '{"cap":'
}

@test "ratchet check: a total below the minimum fails whatever its floor" {
	# The total is held to the minimum as each file is.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 84, files: {"a.go": {statements: 84}, "b.go": {statements: 90}},
		totals: {statements: 0}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output "coverage ratchet FAILED:
${out_of_step}
    lift TOTAL statements 0% -> 84%
  a.go statements 75% < required 84%
  TOTAL statements 83.33% < required 84%"
}

@test "ratchet seed: each floor the buffer below, never above the cap" {
	# With the minimum out of the way, so only the buffer and the cap act.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {}, totals: {}}'

	# Act
	run --separate-stderr "${ratchet}" seed --reuse

	# Assert
	assert_success
	assert_output 'seeded 2 files; totals {"statements":81.33}'
	assert_json "${baseline}" . \
		'{"buffer":2,"cap":90,"exempt":[],"files":{"a.go":{"statements":73},"b.go":{"statements":90}},"minimum":0,"totals":{"statements":81.33}}'
}

@test "ratchet seed: with no baseline, the default settings make the floors" {
	# A minimum of 80, a cap of 95 and a buffer of 2: a.go at 75% is held to
	# the minimum, b.go at 100% to the cap, and the total at 83.33% to 81.33.

	# Arrange
	ratchet_repo
	two_files

	# Act
	run --separate-stderr "${ratchet}" seed --reuse

	# Assert
	assert_success
	assert_json "${baseline}" . \
		'{"buffer":2,"cap":95,"exempt":[],"files":{"a.go":{"statements":80},"b.go":{"statements":95}},"minimum":80,"totals":{"statements":81.33}}'
}

@test "ratchet check: a baseline without a minimum is held to the default" {
	# A floor below the default minimum is out of step, and a file below it
	# fails.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 95, buffer: 2, files: {"a.go": {statements: 70}, "b.go": {statements: 90}}, totals: {statements: 70}}'

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 1
	assert_output "coverage ratchet FAILED:
${out_of_step}
    lift a.go statements 70% -> 80%
    lift TOTAL statements 70% -> 80%
  a.go statements 75% < required 80%"
}

@test "ratchet sync: a baseline without a minimum gains none" {
	# The floors are lifted to the default, and the baseline gains no setting
	# it did not have, which the bot would refuse to commit.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 95, buffer: 2, files: {"a.go": {statements: 70}, "b.go": {statements: 90}}, totals: {statements: 70}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" . \
		'{"buffer":2,"cap":95,"files":{"a.go":{"statements":80},"b.go":{"statements":90}},"totals":{"statements":80}}'
}

@test "ratchet bump: a baseline without a minimum gains none" {
	# The bump raises and lifts as the defaults say, and writes no setting
	# the baseline did not have.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 95, buffer: 2, files: {"a.go": {statements: 80}, "b.go": {statements: 90}}, totals: {statements: 80}}'

	# Act
	run --separate-stderr "${ratchet}" bump --reuse

	# Assert
	assert_success
	assert_output changed=true
	assert_json "${baseline}" . \
		'{"buffer":2,"cap":95,"files":{"a.go":{"statements":80},"b.go":{"statements":95}},"totals":{"statements":81.33}}'
}

@test "ratchet sync: a baseline without cap or buffer uses their defaults" {
	# A hand-written baseline may hold floors alone; a new file then gets its
	# floor from the default settings: a.go at 75% is held to 80.

	# Arrange
	ratchet_repo
	two_files
	floors '{files: {"b.go": {statements: 90}}, totals: {statements: 80}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" .files '{"a.go":{"statements":80},"b.go":{"statements":90}}'
}

@test "ratchet sync: a baseline without files or totals gets them" {
	# A new measure gets its floor, whether it is a file or the total.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" '{files, totals}' \
		'{"files":{"a.go":{"statements":73},"b.go":{"statements":90}},"totals":{"statements":81.33}}'
}

@test "ratchet sync: keys the ratchet does not know are kept" {
	# The bot refuses a baseline whose settings changed, so writing one must
	# not drop what it does not read.

	# Arrange
	ratchet_repo
	two_files
	floors '{note: "kept", cap: 90, buffer: 2, minimum: 0, files: {"b.go": {statements: 90}}, totals: {statements: 80}}'

	# Act
	run --separate-stderr "${ratchet}" sync --reuse

	# Assert
	assert_success
	assert_json "${baseline}" .note '"kept"'
}

@test "ratchet bump: a floor cleared by more than the buffer rises" {
	# To the buffer below the new coverage.

	# Arrange
	ratchet_repo
	two_files
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 70}, "b.go": {statements: 90}},
		totals: {statements: 70}}'

	# Act
	run --separate-stderr "${ratchet}" bump --reuse

	# Assert
	assert_success
	assert_output changed=true
	assert_json "${baseline}" '{files, totals}' \
		'{"files":{"a.go":{"statements":73},"b.go":{"statements":90}},"totals":{"statements":81.33}}'
}

@test "ratchet bump: coverage within the buffer leaves the baseline as it is" {
	# Byte for byte, so main gets no commit for it.

	# Arrange
	ratchet_repo
	two_files
	floors '{buffer: 2, cap: 90, minimum: 0, files: {"a.go": {statements: 73.5}, "b.go": {statements: 90}},
		totals: {statements: 81.5}}'
	cp "${baseline}" "${FAKE}/before.json"

	# Act
	run --separate-stderr "${ratchet}" bump --reuse

	# Assert
	assert_success
	assert_output changed=false
	assert_unchanged "${FAKE}/before.json" "${baseline}"
}

@test "ratchet bump: a hand-written floor is still held to the buffer" {
	# A floor edited by hand can carry more decimals than the ratchet writes.
	# Coverage exactly the buffer above it has not cleared it, even though the
	# rounded candidate (73.01) is above the floor (73.005).

	# Arrange
	ratchet_repo
	profile "a.go:1.1,2.2 15001 1" "a.go:3.1,4.2 4999 0"
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"a.go": {statements: 73.005}},
		totals: {statements: 73.005}}'

	# Act
	run --separate-stderr "${ratchet}" bump --reuse

	# Assert
	assert_success
	assert_output changed=false
}

@test "ratchet bump: onboards new files and prunes gone ones" {
	# Each is a change to commit, and the report says which.

	# Arrange
	ratchet_repo
	profile "new.go:1.1,2.2 3 1" "new.go:3.1,4.2 1 0"
	floors '{cap: 90, buffer: 2, minimum: 0, files: {"gone.go": {statements: 90}}, totals: {statements: 90}}'

	# Act
	run --separate-stderr "${ratchet}" bump --reuse

	# Assert
	assert_success
	assert_output changed=true
	assert_json "${baseline}" .files '{"new.go":{"statements":73}}'
	assert_stderr $'coverage ratchet updated 2 floor(s):\n  onboard new.go statements -> 73%\n  prune gone.go'
}

@test "ratchet: a profile with no statements fails" {
	# The tests measured nothing, which must not pass as full coverage.

	# Arrange
	ratchet_repo
	profile

	# Act
	run --separate-stderr "${ratchet}" check --reuse

	# Assert
	assert_failure 3
}

@test "ratchet: with no profile to reuse, it runs the tests" {
	# It measures rather than failing.

	# Arrange
	ratchet_repo
	fresh_profile

	# Act
	run --separate-stderr "${ratchet}" total --reuse

	# Assert
	assert_success
	assert_output 100
	assert_logged go-calls "test -count=1 -coverprofile=${FAKE}/repo/coverage.out ./..."
}

@test "ratchet: without --reuse, an old profile is measured afresh" {
	# A profile left from an earlier run is reused only when asked for, so a
	# local check measures the tree as it is now.

	# Arrange
	ratchet_repo
	two_files
	fresh_profile

	# Act
	run --separate-stderr "${ratchet}" total

	# Assert
	assert_success
	assert_output 100
}

@test "ratchet: failing tests fail it" {
	# Whatever they covered.

	# Arrange
	ratchet_repo
	fresh_profile
	echo 1 >"${FAKE}/go-test-status"

	# Act
	run --separate-stderr "${ratchet}" check

	# Assert
	assert_failure 1
}

# Checks that a call with these malformed arguments is a usage error.
assert_ratchet_usage_error() {
	echo "# ratchet [$*]"
	# Arrange
	fresh
	ratchet_repo
	two_files

	# Act
	run --separate-stderr "${ratchet}" "$@"

	# Assert
	assert_failure 2
	assert_logged go-calls ""
}

@test "ratchet: usage errors" {
	# Arguments are checked before anything runs, so a typo cannot run the
	# tests or rewrite the baseline in some other mode.
	assert_ratchet_usage_error raise
	assert_ratchet_usage_error bump --reused
	assert_ratchet_usage_error sync --reused
}
