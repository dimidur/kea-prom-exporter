#!/usr/bin/env bats
# Tests for .githooks/commit-msg, with the fake go handing out a stand-in for
# commitlint.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"
# shellcheck source-path=SCRIPTDIR source=git.bash
source "${BATS_TEST_DIRNAME:?}/git.bash"

@test "commit-msg: lints the message file with the pinned commitlint and the repository's config" {
	# Without --config, commitlint takes the config in the working directory,
	# or none.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'feat: the message\n' >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_success
	assert_logged commitlint-calls "lint --config ${root}/.commitlint.yaml --message message"
	assert_logged go-dirs "${root}/tools"$'\n'"${root}/tools"
}

@test "commit-msg: commitlint's verdict is the hook's" {
	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'REJECT this\n' >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_failure 1
	assert_logged commitlint-messages "REJECT this"
}

@test "commit-msg: commitlint is given no stdin to read" {
	# commitlint reads any stdin that is not a character device in preference
	# to --message, so a hook run with stdin attached, as a loop over commits
	# runs it, would lint the wrong text.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'feat: the message\n' >message
	printf 'other text\n' >other

	# Act
	run --separate-stderr "${hook}" message <other

	# Assert
	assert_success
	assert_logged commitlint-stdin "character device"
}

@test "commit-msg: builds commitlint for this machine, whatever the user's own builds are set to" {
	# A contributor building the exporter for another platform sets GOOS and
	# GOARCH, which would build commitlint for that platform; one on an old
	# GOPATH project turns modules off; a go.work above the clone hides
	# tools/ from go, or asks it for another go.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'feat: the message\n' >message

	# Act
	run --separate-stderr env GOOS=windows GOARCH=arm64 GO111MODULE=off GOWORK=/elsewhere/go.work \
		"${hook}" message

	# Assert
	assert_success
	assert_logged go-env-log "env GOOS=windows GOARCH=arm64 GO111MODULE=on GOWORK=off"$'\n'"tool GOOS=netbsd GOARCH=riscv64 GO111MODULE=on GOWORK=off"
}

@test "commit-msg: a commitlint go cannot build fails the hook, with go's status" {
	# A hook that then let the message through would check nothing.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'feat: the message\n' >message
	echo 7 >"${FAKE}/go-tool-fails"

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_failure 7
	assert_logged commitlint-calls ""
}

# Checks that message $1, whose subject, the first line that is not blank,
# does not start with a letter, is refused.
assert_subject_refused() {
	echo "# message [$1]"
	# Arrange
	fresh
	cd "${BATS_TEST_TMPDIR}" || return
	printf '%b' "$1" >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_failure 1
	assert_stderr "the subject, the first line that is not blank, does not start with a letter"
	assert_logged commitlint-calls ""
}

@test "commit-msg: a subject that does not start with a letter is refused" {
	# git keeps the line as it is when no editor strips it, as with -m, and
	# stores it as the subject, counting only spaces, tabs and carriage
	# returns as blank; commitlint drops a line that starts with # or holds
	# nothing but whitespace, Unicode or ASCII, and judges the line after it.
	assert_subject_refused '# 42 crash on empty leases\n\nfix: handle empty leases\n'
	assert_subject_refused '\n  \n#42 crash\nfix: handle empty leases\n'
	assert_subject_refused ' # 42 crash\n\nfix: handle empty leases\n'
	assert_subject_refused ' fix: a leading space\n'
	assert_subject_refused '\xc2\xa0\nfix: handle empty leases\n'
	assert_subject_refused '\v\nfix: handle empty leases\n'
	assert_subject_refused '\f\nfix: handle empty leases\n'
}

@test "commit-msg: an empty message is refused as one" {
	# CI passes a stored message in a file of its own, and git stores one only
	# with --allow-empty-message.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf '  \n\n' >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_failure 1
	assert_stderr "the message is empty"
	assert_logged commitlint-calls ""
}

@test "commit-msg: a subject after blank lines goes to commitlint" {
	# git drops the blank lines, and stores the first line that is not blank
	# as the subject.

	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf '\n  \nfeat: the subject\n' >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_success
	assert_logged commitlint-calls "lint --config ${root}/.commitlint.yaml --message message"
}

@test "commit-msg: a line that starts with # below the subject goes to commitlint" {
	# Arrange
	cd "${BATS_TEST_TMPDIR}" || return
	printf 'feat: the subject\n\n# a note git strips from the editor\n' >message

	# Act
	run --separate-stderr "${hook}" message

	# Assert
	assert_success
	assert_logged commitlint-messages "feat: the subject"
}

@test "commit-msg: git commit refuses a rejected message" {
	# Arrange
	repository "${FAKE}/repository"
	hooks_on "${root}"
	before="$(git rev-parse HEAD)"

	# Act
	run --separate-stderr git commit -q --allow-empty -m "REJECT this"

	# Assert
	assert_failure
	assert_logged commitlint-messages "REJECT this"
	after="$(git rev-parse HEAD)"
	assert_equal "${after}" "${before}"
}

@test "commit-msg: git merge records its merge, whatever its message" {
	# git runs the hook for a merge too, passing MERGE_MSG, and CI checks no
	# merge commit, so the hook leaves git's merge message alone.

	# Arrange
	repository "${FAKE}/repository"
	diverged
	hooks_on "${root}"

	# Act
	run --separate-stderr git merge -q --no-ff -m "REJECT the merge" side

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	git rev-parse -q --verify HEAD^2
}

@test "commit-msg: the commit that ends a conflicted merge is let through" {
	# Once the conflicts are resolved, git commit records the merge, and
	# passes COMMIT_EDITMSG instead.

	# Arrange
	repository "${FAKE}/repository"
	git switch -q -c side
	echo side >file
	git add file
	commit "feat: on the side"
	git switch -q main
	echo main >file
	git add file
	commit "fix: on main"
	side="$(git rev-parse side)"
	# Conflicts, leaving git commit to record the merge.
	git merge -q side >/dev/null || true
	echo resolved >file
	git add file
	hooks_on "${root}"

	# Act
	run --separate-stderr git commit -q -m "REJECT the merge"

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	second_parent="$(git rev-parse HEAD^2)"
	assert_equal "${second_parent}" "${side}"
}

@test "commit-msg: a merge in a linked worktree is let through too" {
	# A linked worktree keeps its MERGE_HEAD and MERGE_MSG apart from the
	# main one's, where git looks for them.

	# Arrange
	repository "${FAKE}/repository"
	git switch -q -c side
	commit "feat: on the side"
	git switch -q main
	git worktree add -q -b linked "${FAKE}/linked"
	cd "${FAKE}/linked" || return
	commit "fix: in the worktree"
	hooks_on "${root}"

	# Act
	run --separate-stderr git merge -q --no-ff -m "REJECT the merge" side

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	git rev-parse -q --verify HEAD^2
}

@test "commit-msg: a commit in a linked worktree is checked" {
	# Arrange
	repository "${FAKE}/repository"
	git worktree add -q -b linked "${FAKE}/linked"
	cd "${FAKE}/linked" || return
	hooks_on "${root}"

	# Act
	run --separate-stderr git commit -q --allow-empty -m "REJECT this"

	# Assert
	assert_failure
	assert_logged commitlint-messages "REJECT this"
}

@test "commit-msg: git's merge message is known however its path is written" {
	# A tool that runs the hook itself may name the file by another path to
	# the same file, such as an absolute one.

	# Arrange
	repository "${FAKE}/repository"
	git rev-parse HEAD >.git/MERGE_HEAD
	printf 'REJECT the merge\n' >.git/MERGE_MSG

	# Act
	run --separate-stderr "${hook}" "${PWD}/.git/../.git/MERGE_MSG"

	# Assert
	assert_success
	assert_logged commitlint-calls ""
}

@test "commit-msg: during a merge, another message is still checked" {
	# Only git's own message file marks the merge being recorded; the CI
	# check passes other files, which must not be waved through.

	# Arrange
	repository "${FAKE}/repository"
	git rev-parse HEAD >.git/MERGE_HEAD
	printf 'REJECT this\n' >"${FAKE}/message"

	# Act
	run --separate-stderr "${hook}" "${FAKE}/message"

	# Assert
	assert_failure 1
	assert_logged commitlint-messages "REJECT this"
}

@test "commit-msg: a branch named MERGE_HEAD marks no merge" {
	# Only git's MERGE_HEAD file does; the name also resolves to a branch or
	# a tag.

	# Arrange
	repository "${FAKE}/repository"
	git branch MERGE_HEAD
	hooks_on "${root}"

	# Act
	run --separate-stderr git commit -q --allow-empty -m "REJECT this"

	# Assert
	assert_failure
	assert_logged commitlint-messages "REJECT this"
}

@test "commit-msg: a merge amended with its message unchanged is let through" {
	# git commit --amend --no-edit puts a fix into the merge, such as a
	# corrected conflict resolution, and CI checks no merge commit.

	# Arrange
	merged "${FAKE}/repository"
	merge="$(git rev-parse HEAD)"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr git commit -q --amend --no-edit

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	amended="$(git rev-parse HEAD)"
	refute [ "${amended}" = "${merge}" ]
	git rev-parse -q --verify HEAD^2
}

# Checks that a merge whose message holds a line that starts with # is let
# through when amended with its message unchanged, by the rest of the line as
# git commit's options.
assert_merge_with_heading_amended() {
	echo "# $1"
	# Arrange
	fresh
	merged "${FAKE}/repository" -m "## Summary"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr env GIT_EDITOR=true git commit -q --amend "${@:2}"

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	git rev-parse -q --verify HEAD^2
}

@test "commit-msg: a merge whose message holds lines that start with # is amended too" {
	# git keeps them when no editor ran, as with -m, and GitHub can put a pull
	# request's description, headings and all, in its merges; an editor's
	# file holds them among git's own comment lines.
	assert_merge_with_heading_amended "--no-edit" --no-edit
	assert_merge_with_heading_amended "the editor"
	assert_merge_with_heading_amended "the editor, with the diff of git commit -v" -v
}

@test "commit-msg: a signed merge is amended too, whatever log.showSignature says" {
	# With it on, git log puts the signature's report before the message.

	# Arrange: a merge signed with a key of the test's own.
	ssh-keygen -q -t ed25519 -N '' -f "${BATS_TEST_TMPDIR}/key"
	export GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=gpg.format GIT_CONFIG_VALUE_0=ssh \
		GIT_CONFIG_KEY_1=user.signingkey GIT_CONFIG_VALUE_1="${BATS_TEST_TMPDIR}/key"
	merged "${FAKE}/repository" -S
	git config log.showSignature true
	shown="$(git log -1 --format=%B HEAD)"
	shown="${shown%%$'\n'*}"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr git commit -q --amend --no-edit

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	refute [ "${shown}" = "REJECT the merge" ]
}

# Checks that a merge amended in the editor, its message unchanged, is let
# through, by the rest of the line as git commit's options.
assert_merge_amended_in_editor() {
	echo "# $1"
	# Arrange
	fresh
	merged "${FAKE}/repository"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr env GIT_EDITOR=true git commit -q --amend "${@:2}"

	# Assert
	assert_success
	assert_logged commitlint-calls ""
	git rev-parse -q --verify HEAD^2
}

@test "commit-msg: a merge amended in the editor, its message unchanged, is let through" {
	# The editor's file holds git's template, and with -v the diff below a
	# scissors line, around the message as stored.
	assert_merge_amended_in_editor "the template"
	assert_merge_amended_in_editor "the template and the diff of git commit -v" -v
}

# Checks that a merge whose stored message, with the paragraph given, is not
# whitespace-clean is let through when amended, by the rest of the line as
# git's options before the commit command.
assert_unclean_merge_amended() {
	echo "# $1"
	# Arrange
	fresh
	merged "${FAKE}/repository" --cleanup=verbatim -m "$2"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr git "${@:3}" commit -q --amend --no-edit

	# Assert
	assert_success
	assert_logged commitlint-calls ""
}

@test "commit-msg: a merge whose stored message is not whitespace-clean is amended too" {
	# git cleans the message's whitespace as it writes its own file, unless
	# told to keep the message verbatim; a line that starts with #, as in a
	# pull request's description, is the message's own.
	assert_unclean_merge_amended "git's default cleanup" $'trailing spaces   \r'
	assert_unclean_merge_amended "commit.cleanup=verbatim" $'trailing spaces   \r' -c commit.cleanup=verbatim
	assert_unclean_merge_amended "a # line, commit.cleanup=verbatim" $'## Summary  \r\nmore  ' -c commit.cleanup=verbatim
}

@test "commit-msg: a merge amended with a new message is checked" {
	# Arrange
	merged "${FAKE}/repository"
	hooks_on "${root}"

	# Act
	run --separate-stderr git commit -q --amend -m "REJECT the new message"

	# Assert
	assert_failure
	assert_logged commitlint-messages "REJECT the new message"
}

@test "commit-msg: a merge's message in another file is checked" {
	# CI passes each commit's message in a file of its own, never git's.

	# Arrange
	merged "${FAKE}/repository"
	git log -1 --format=%B HEAD >"${FAKE}/message"

	# Act
	run --separate-stderr "${hook}" "${FAKE}/message"

	# Assert
	assert_failure 1
	assert_logged commitlint-messages "REJECT the merge"
}

@test "commit-msg: an ordinary commit amended with its message unchanged is checked" {
	# Arrange
	repository "${FAKE}/repository"
	commit "REJECT this"
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run --separate-stderr git commit -q --amend --no-edit

	# Assert
	assert_failure
	assert_logged commitlint-messages "REJECT this"
}

# Checks that a message of nothing but comments is refused, by the rest of
# the line as git commit's options.
assert_comments_only_refused() {
	echo "# $1"
	# Arrange
	fresh
	repository "${FAKE}/repository"
	hooks_on "${root}"
	echo change >file
	git add file
	before="$(git rev-parse HEAD)"

	# Act
	run --separate-stderr env GIT_EDITOR=true git commit -q "${@:2}"

	# Assert
	assert_failure 1
	assert_stderr --partial "the message holds nothing but comment lines, which git keeps as the message when no editor ran"
	assert_logged commitlint-calls ""
	after="$(git rev-parse HEAD)"
	assert_equal "${after}" "${before}"
}

@test "commit-msg: a message of nothing but comments is refused, whether git would keep it or not" {
	# git keeps one given with -m as the message, and strips one from the
	# editor to nothing, but runs the hook first, with no sign of which.
	assert_comments_only_refused "-m, which git would keep" -m "#42 crash"
	assert_comments_only_refused "the editor's template left as it is"
	assert_comments_only_refused "the template and the diff of git commit -v" -v
}

# Checks that arguments other than a single message file are a usage error.
assert_hook_usage_error() {
	echo "# $1"
	# Arrange
	fresh

	# Act
	run --separate-stderr "${hook}" "${@:2}"

	# Assert
	assert_failure 2
	assert_stderr "usage: ${hook} <message-file>"
	assert_logged commitlint-calls ""
}

@test "commit-msg: usage error" {
	# git passes one message file; anything else is not git calling.
	assert_hook_usage_error "no arguments"
	assert_hook_usage_error "two arguments" message other
}
