#!/usr/bin/env bats
# What .githooks/commit-msg accepts, by the real commitlint and the rules in
# .commitlint.yaml, and how the real go builds it.
#
# Usage:
#   .github/scripts/test-scripts.sh .github/scripts/tests/commitlint

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

# Runs the hook on one message, as git does, with the environment the rest of
# the line sets; its verdict, commitlint's or its own, is in ${output}.
lint() {
	# Arrange
	printf '%b' "$1" >"${BATS_TEST_TMPDIR}/message"

	# Act
	run env "${@:2}" "${hook}" "${BATS_TEST_TMPDIR}/message"
}

# One message the rules accept.
accepted() {
	echo "# accepted: [$1] ${*:2}"
	lint "$@"

	# Assert
	assert_success
}

# One message the rules reject, by a verdict rather than any failure.
rejected() {
	echo "# rejected: [$1] ${*:2}"
	lint "$@"

	# Assert
	assert_failure 1
	assert_output --regexp 'Errors:|does not start with a letter|nothing but comment lines|is empty'
}

@test "rules: every type is accepted" {
	accepted 'feat: add a metric\n'
	accepted 'fix: add a metric\n'
	accepted 'docs: add a metric\n'
	accepted 'style: add a metric\n'
	accepted 'refactor: add a metric\n'
	accepted 'perf: add a metric\n'
	accepted 'test: add a metric\n'
	accepted 'build: add a metric\n'
	accepted 'ci: add a metric\n'
	accepted 'chore: add a metric\n'
	accepted 'revert: add a metric\n'
}

@test "rules: scopes, breaking changes and footers are accepted" {
	accepted 'fix(parser): handle empty leases\n'
	accepted 'feat!: drop the v1 endpoint\n'
	accepted 'feat(api)!: drop the v1 endpoint\n'
	accepted 'feat: drop the v1 endpoint\n\nBREAKING CHANGE: it is gone\n'
	accepted 'build(deps): update module github.com/owner/module to v1.2.3\n'
}

@test "rules: a header runs to 100 bytes" {
	# 6 bytes of type, then 94 or 95 of description.
	accepted "feat: $(printf 'a%.0s' {1..94})\n"
	rejected "feat: $(printf 'a%.0s' {1..95})\n"
	# 47 two-byte characters, a UTF-8 a-umlaut each: 53 characters, 100 bytes.
	accepted "feat: $(printf '\xc3\xa4%.0s' {1..47})\n"
	rejected "feat: $(printf '\xc3\xa4%.0s' {1..48})\n"
}

@test "rules: a body line has no length limit" {
	# Dependency updates quote long URLs.
	accepted "build: update a module\n\nSee https://example.com/$(printf 'u%.0s' {1..120})\n"
}

@test "rules: git's revert and reapply subjects are accepted" {
	# git writes them itself, and git revert runs no commit-msg hook.
	accepted 'Revert "feat: add a metric"\n'
	accepted 'Revert "Revert "feat: add a metric""\n'
	accepted 'Reapply "feat: add a metric"\n'
	rejected 'Revert "feat: add a metric" and more\n'
}

@test "rules: a type is lower case" {
	# The specification lets a type be any case; commitlint, and so this
	# repository, takes only the spelling the config lists.
	rejected 'Feat: add a metric\n'
	rejected 'FIX: add a metric\n'
}

@test "rules: a header that is not a Conventional Commit is rejected" {
	rejected 'add a metric\n'
	rejected 'feature: add a metric\n'
	rejected 'feat:add a metric\n'
	rejected 'feat: \n'
	rejected 'feat(): add a metric\n'
}

@test "rules: fixup, squash and amend commits are rejected" {
	# main takes merge commits, so it would keep them as they are.
	rejected 'fixup! feat: add a metric\n'
	rejected 'squash! feat: add a metric\n'
	rejected 'amend! feat: add a metric\n'
}

@test "rules: a merge's subject is rejected" {
	# Only the merge git is recording is let through, by the hook itself.
	rejected "Merge branch 'side'\n"
	rejected 'Merge pull request #1 from owner/side\n'
}

@test "rules: the first line is the subject, as git stores it" {
	# git keeps a line that starts with # when no editor ran, as with -m, and
	# keeps leading whitespace, Unicode whitespace included, so such a first
	# line is the subject.
	rejected '# 42 crash on empty leases\n\nfix: handle empty leases\n'
	rejected ' # 42 crash\n\nfix: handle empty leases\n'
	rejected '\t# 42 crash\n\nfix: handle empty leases\n'
	rejected ' fix: a leading space\n'
	rejected '\xc2\xa0\nfix: handle empty leases\n'
	rejected '\v\nfix: handle empty leases\n'
	rejected '\f\nfix: handle empty leases\n'
	accepted 'feat: the subject\n\n# a note git strips from the editor\n'
}

@test "rules: a message with no subject is rejected" {
	rejected ''
	rejected '  \n\n'
	rejected '\n# Please enter the commit message for your changes.\n#\n'
	rejected '\n# Please enter.\n# ------------------------ >8 ------------------------\ndiff --git a/f b/f\n+feat: not a message\n'
}

@test "rules: what git commit -v adds below the subject is no subject" {
	accepted 'fix: verbose\n# ------------------------ >8 ------------------------\n# Do not modify.\ndiff --git a/f b/f\n+x\n'
}

@test "rules: a conventional header with windows line ends is accepted" {
	accepted 'feat: add a metric\r\n\r\nbody\r\n'
}

@test "rules: the message file is what is judged, whatever stdin holds" {
	# Arrange
	printf 'feat: the message\n' >"${BATS_TEST_TMPDIR}/message"

	# Act
	run --separate-stderr "${hook}" "${BATS_TEST_TMPDIR}/message" <<<"not conventional"

	# Assert
	assert_success
}

@test "rules: settings for the user's own builds do not reach commitlint's" {
	# A contributor building the exporter for another platform sets GOOS and
	# GOARCH, which would build commitlint for that platform; one working on
	# an old GOPATH project turns modules off, which leaves go no tools/go.mod
	# to read, in the environment or with go env -w; and a go.work above the
	# clone hides tools/ from go.

	# Arrange: a go env -w file that turns modules off; a workspace of
	# another module; and one that asks for a go no one has.
	printf 'GO111MODULE=off\n' >"${BATS_TEST_TMPDIR}/goenv"
	mkdir -p "${BATS_TEST_TMPDIR}/workspace/other" "${BATS_TEST_TMPDIR}/future/other"
	printf 'module example.com/other\n\ngo 1.21\n' >"${BATS_TEST_TMPDIR}/workspace/other/go.mod"
	printf 'go 1.21\n\nuse ./other\n' >"${BATS_TEST_TMPDIR}/workspace/go.work"
	printf 'module example.com/other\n\ngo 1.21\n' >"${BATS_TEST_TMPDIR}/future/other/go.mod"
	printf 'go 1.99.0\n\nuse ./other\n' >"${BATS_TEST_TMPDIR}/future/go.work"

	accepted 'feat: add a metric\n' GOOS=windows GOARCH=arm64
	accepted 'feat: add a metric\n' GO111MODULE=off
	accepted 'feat: add a metric\n' GOENV="${BATS_TEST_TMPDIR}/goenv"
	accepted 'feat: add a metric\n' GOWORK="${BATS_TEST_TMPDIR}/workspace/go.work"
	accepted 'feat: add a metric\n' GOWORK="${BATS_TEST_TMPDIR}/future/go.work"
	accepted 'feat: add a metric\n' GOFLAGS=-mod=vendor
	rejected 'not conventional\n' GOOS=windows GOARCH=arm64
}

@test "rules: git commit, with the hook on, refuses a message and records another" {
	# Arrange
	repository "${BATS_TEST_TMPDIR}/repository"
	hooks_on "${root}"

	# Act
	run git commit -q --allow-empty -m "not conventional"
	refused="${status}"
	run git commit -q --allow-empty -m "feat: a fine message"

	# Assert
	assert_equal "${refused}" 1
	assert_success
	subject="$(git log -1 --format=%s)"
	assert_equal "${subject}" "feat: a fine message"
}

@test "rules: git commit, with the hook on, refuses a message of nothing but comments" {
	# git would store it as the message, since no editor ran.

	# Arrange
	repository "${BATS_TEST_TMPDIR}/repository"
	hooks_on "${root}"
	before="$(git rev-parse HEAD)"

	# Act
	run git commit -q --allow-empty -m "#42 crash"

	# Assert
	assert_failure 1
	assert_output --partial "the message holds nothing but comment lines"
	after="$(git rev-parse HEAD)"
	assert_equal "${after}" "${before}"
}

@test "rules: git commit --amend --no-edit, with the hook on, amends a merge" {
	# Arrange
	repository "${BATS_TEST_TMPDIR}/repository"
	diverged
	git merge -q --no-ff --no-edit side
	hooks_on "${root}"
	echo fix >file
	git add file

	# Act
	run git commit -q --amend --no-edit

	# Assert
	assert_success
	git rev-parse -q --verify HEAD^2
	git cat-file -e HEAD:file
}

# The pinned commitlint itself, which the hook works around, built as the hook
# builds it, whatever is set for the user's own builds.
commitlint() {
	local host
	host="$(GOWORK=off go -C "${root}/tools" env GOHOSTOS GOHOSTARCH)"
	"$(GOOS="${host%%[[:space:]]*}" GOARCH="${host##*[[:space:]]}" GO111MODULE=on GOWORK=off \
		go -C "${root}/tools" tool -n commitlint)" "$@"
}

@test "canary: commitlint still reads a piped stdin in preference to --message" {
	# The hook gives it /dev/null for this; when a new commitlint stops, this
	# fails, and the workaround can go.

	# Arrange
	printf 'not conventional\n' >"${BATS_TEST_TMPDIR}/message"

	# Act
	run commitlint lint --config "${root}/.commitlint.yaml" --message "${BATS_TEST_TMPDIR}/message" \
		< <(printf 'feat: from stdin\n')

	# Assert
	assert_success
}

@test "canary: commitlint still skips a first line that starts with #" {
	# The hook refuses such a subject first, since git keeps it when no
	# editor ran; when a new commitlint stops, this fails, and the
	# workaround can go.

	# Arrange
	printf '# 42 crash\n\nfix: handle empty leases\n' >"${BATS_TEST_TMPDIR}/message"

	# Act
	run commitlint lint --config "${root}/.commitlint.yaml" --message "${BATS_TEST_TMPDIR}/message" </dev/null

	# Assert
	assert_success
}
