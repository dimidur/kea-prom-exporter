#!/usr/bin/env bash
# Commits updated coverage floors to main, on top of the commit they were
# measured on: docs/explanation/project.md, "Coverage is held to a ratchet".
# GitHub refuses the commit once main has moved on, which is tolerated, since
# the run for the newer commit updates the floors; any other refusal fails.
#
# The floors come from a job that runs the tests and their dependencies, so
# they are committed only if they are one JSON document that the ratchet's
# rule permits in place of the baseline committed at that commit (permitted,
# in ratchet.jq), and every file they add or drop exists or is gone as that
# implies.
#
# Usage:
#   .github/scripts/commit-floors.sh <measured-commit> <floors> <baseline>
#
# measured-commit  the commit the floors were measured on
# floors           the updated coverage-baseline.json
# baseline         coverage-baseline.json in a checkout of that commit; a
#                  file whose floors are added or dropped is looked for in
#                  that checkout
#
# Needs GH_TOKEN and GITHUB_REPOSITORY. Exit status: 1 when the floors break
# the ratchet's rule, main refuses the commit without having moved on or
# cannot be read after refusing it, or GITHUB_REPOSITORY is not set; 2 on a
# usage error.
set -euo pipefail
shopt -s inherit_errexit

if [[ "$#" -ne 3 ]]; then
	echo "usage: $0 <measured-commit> <floors> <baseline>" >&2
	exit 2
fi
measured="$1"
floors="$2"
baseline="$3"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"

# The floors are read as a whole (--slurp), so a file of several documents is
# refused rather than judged by its last; anything jq cannot read fails the
# check as well.
# shellcheck disable=SC2016 # $old is jq's, not the shell's
if ! jq -e -s -L "$(dirname "$0")" --slurpfile old "${baseline}" \
	'include "ratchet"; length == 1 and (.[0] | permitted($old[0]))' "${floors}" >/dev/null 2>&1; then
	echo "::error::the updated floors do not keep the ratchet's rule; nothing committed"
	exit 1
fi
checkout="$(dirname "${baseline}")"
# shellcheck disable=SC2016 # $new is jq's, not the shell's
dropped="$(jq -r --slurpfile new "${floors}" \
	'(.files // {} | keys) - ($new[0].files | keys) | .[]' "${baseline}")"
while IFS= read -r path; do
	if [[ -n "${path}" && -e "${checkout}/${path}" ]]; then
		echo "::error::the updated floors drop ${path}, which still exists; nothing committed"
		exit 1
	fi
done <<<"${dropped}"
# shellcheck disable=SC2016 # $old is jq's, not the shell's
added="$(jq -r --slurpfile old "${baseline}" \
	'(.files | keys) - ($old[0].files // {} | keys) | .[]' "${floors}")"
while IFS= read -r path; do
	if [[ -n "${path}" && ! -e "${checkout}/${path}" ]]; then
		echo "::error::the updated floors add ${path}, which does not exist; nothing committed"
		exit 1
	fi
done <<<"${added}"

if "$(dirname "$0")/commit-file.sh" main "${measured}" coverage-baseline.json \
	"${floors}" "ci: update the coverage floors [skip ci]"; then
	exit 0
fi
if ! landed="$(gh api "repos/${repo}/commits/main" --jq .sha)"; then
	echo "::error::main refused the updated floors, and cannot be read to say why"
	exit 1
fi
if [[ "${landed}" != "${measured}" ]]; then
	echo "::notice::main moved on during this run; its next run updates the floors"
	exit 0
fi
echo "::error::main refused the updated floors without having moved on"
exit 1
