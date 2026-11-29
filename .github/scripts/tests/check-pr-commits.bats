#!/usr/bin/env bats
# Tests for .github/scripts/check-pr-commits.sh, run beside the stand-in for
# the commit-msg hook in .github/scripts/fakes/githooks/.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"
# shellcheck source-path=SCRIPTDIR source=git.bash
source "${BATS_TEST_DIRNAME:?}/git.bash"

# A copy of the script, with the stand-in where it looks for the hook.
setup_file() {
	local tree="${BATS_FILE_TMPDIR:?}/tree"
	mkdir -p "${tree}/.github/scripts" "${tree}/.githooks"
	cp "${BATS_TEST_DIRNAME:?}/../check-pr-commits.sh" "${tree}/.github/scripts/"
	cp "${BATS_TEST_DIRNAME:?}/../fakes/githooks/commit-msg.sh" "${tree}/.githooks/commit-msg"
}
script="${BATS_FILE_TMPDIR:-}/tree/.github/scripts/check-pr-commits.sh"

@test "check-pr-commits: checks every commit, newest first, then the title" {
	# A pull request is checked as a whole: each commit it adds, and the
	# title, which becomes its line in the release notes.

	# Arrange
	repository "${FAKE}/repository"
	commit "feat: first"
	commit "fix: second"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_success
	assert_logged hook-messages $'fix: second\nfeat: first\nci: the title'
	refute_line --partial "::error::"
}

@test "check-pr-commits: passes each commit's whole message" {
	# The hook judges the body as well as the subject when its rules do.

	# Arrange
	repository "${FAKE}/repository"
	commit "feat: a fine subject" -m "REJECT in the body"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_failure 1
	assert_line --regexp '^::error::commit [0-9a-f]+ is not a Conventional Commit, or could not be checked$'
}

@test "check-pr-commits: passes a signed commit's message alone, whatever log.showSignature says" {
	# With it on, git log puts the signature's report before the message.

	# Arrange: a commit signed with a key of the test's own.
	repository "${FAKE}/repository"
	ssh-keygen -q -t ed25519 -N '' -f "${BATS_TEST_TMPDIR}/key"
	git -c gpg.format=ssh -c user.signingkey="${BATS_TEST_TMPDIR}/key" \
		commit -q --allow-empty -S -m "feat: signed"
	git config log.showSignature true
	shown="$(git log -1 --format=%B HEAD)"
	shown="${shown%%$'\n'*}"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_success
	assert_logged hook-messages $'feat: signed\nci: the title'
	assert_line --regexp '^commit [0-9a-f]+ feat: signed$'
	refute [ "${shown}" = "feat: signed" ]
}

@test "check-pr-commits: reports every rejected commit before failing" {
	# Stopping at the first would hide the others until the next push.

	# Arrange
	repository "${FAKE}/repository"
	commit "REJECT one"
	commit "feat: fine"
	commit "REJECT two"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_failure 1
	assert_logged hook-messages $'REJECT two\nfeat: fine\nREJECT one\nci: the title'
	errors="$(grep -c '^::error::commit ' <<<"${output}")"
	assert_equal "${errors}" 2
}

@test "check-pr-commits: merge commits are not checked" {
	# git writes a merge's message, and a branch brought up to date with
	# main gains merges no one wrote.

	# Arrange
	merged "${FAKE}/repository"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_success
	assert_logged hook-messages $'fix: on main\nfeat: on the side\nci: the title'
}

@test "check-pr-commits: a rejected title fails" {
	# The title is checked even when every commit passes.

	# Arrange
	repository "${FAKE}/repository"
	commit "feat: fine"

	# Act
	run --separate-stderr "${script}" base HEAD "REJECT the title"

	# Assert
	assert_failure 1
	assert_line "::error::the pull request's title is not a Conventional Commit, or could not be checked"
}

@test "check-pr-commits: a hook that cannot check a message fails the check" {
	# A hook whose go cannot build commitlint judges nothing.

	# Arrange
	repository "${FAKE}/repository"
	commit "feat: fine"
	echo 2 >"${FAKE}/hook-status"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_failure 1
	assert_line --regexp '^::error::commit [0-9a-f]+ is not a Conventional Commit, or could not be checked$'
}

@test "check-pr-commits: a range with no commits fails" {
	# A check that saw no commits has checked nothing, and must not pass as
	# if it had.

	# Arrange
	repository "${FAKE}/repository"

	# Act
	run --separate-stderr "${script}" base HEAD "ci: the title"

	# Assert
	assert_failure 1
	assert_output "::error::base..HEAD holds no commits to check"
	assert_logged hook-messages ""
}

@test "check-pr-commits: a range git cannot read fails" {
	# A base the checkout lacks must not read as an empty pull request.

	# Arrange
	repository "${FAKE}/repository"
	commit "feat: fine"

	# Act
	run --separate-stderr "${script}" unknown-base HEAD "ci: the title"

	# Assert
	assert_failure 128
	assert_logged hook-messages ""
}

@test "check-pr-commits: usage error" {
	# Without the title, the check would pass a pull request whose title was
	# never read.

	# Arrange
	repository "${FAKE}/repository"

	# Act
	run --separate-stderr "${script}" base HEAD

	# Assert
	assert_failure 2
	assert_logged hook-messages ""
}
