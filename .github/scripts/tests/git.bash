# shellcheck shell=bash
# Repositories for the tests that commit, the hermetic ones beside this file
# and the commitlint ones below it alike. git's configuration is kept to the
# test, so that its commits need nothing from the machine, and no repository
# is inherited from the caller's environment.

# The checkout this file is in, and its commit-msg hook.
root="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
# shellcheck disable=SC2034 # Used by the tests that source this file.
hook="${root}/.githooks/commit-msg"

# Enters a new repository at the given path, at a commit tagged base.
repository() {
	unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY
	export GIT_CONFIG_GLOBAL="${BATS_TEST_TMPDIR:?}/gitconfig" GIT_CONFIG_NOSYSTEM=1
	git config --global user.name test
	git config --global user.email test@example.com
	git config --global init.defaultBranch main
	git init -q "$1"
	cd "$1" || return
	commit "ci: the base"
	git tag base
}

# A commit with the given -m messages.
commit() {
	git commit -q --allow-empty -m "$@"
}

# A branch named side with a commit of its own, and main a commit on, left
# checked out and ready to merge side.
diverged() {
	git switch -q -c side
	commit "feat: on the side"
	git switch -q main
	commit "fix: on main"
}

# Enters a new repository at the given path whose HEAD is a merge of side,
# made with no hook on, with the rest of the line as git merge's further
# options.
merged() {
	repository "$1"
	diverged
	git merge -q --no-ff -m "REJECT the merge" "${@:2}" side
}

# Turns on, in the current worktree, the hook of the checkout at the given
# path, as CONTRIBUTING says: by a path relative to the worktree's root, with
# copies there of the hook and what it reads.
hooks_on() {
	cp -R "$1/.githooks" "$1/.commitlint.yaml" "$1/tools" .
	git config core.hooksPath .githooks
}
