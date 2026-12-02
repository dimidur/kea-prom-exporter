#!/usr/bin/env bash
# Checks every commit a pull request adds, and its title, with the commit-msg
# hook: docs/explanation/project.md, "Commits follow Conventional Commits". Each
# rejected message is reported, and the check fails once all have been read.
#
# Usage:
#   .github/scripts/check-pr-commits.sh <base> <head> <title>
#
# base, head  the commits the pull request goes from and to, as git names
#             them; merge commits between them are not checked
# title       the pull request's title
#
# Exit status: 1 when a message is rejected or cannot be checked, or the range
# holds no commits; 2 on a usage error; git's own when git cannot read the
# range.
set -euo pipefail
shopt -s inherit_errexit

if [[ "$#" -ne 3 ]]; then
	echo "usage: $0 <base> <head> <title>" >&2
	exit 2
fi
range="$1..$2"
title="$3"
hook="$(dirname "$0")/../../.githooks/commit-msg"
message="$(mktemp)"
trap 'rm -f "${message}"' EXIT

listed="$(git rev-list --no-merges "${range}")"
if [[ -z "${listed}" ]]; then
	echo "::error::${range} holds no commits to check"
	exit 1
fi
mapfile -t commits <<<"${listed}"

# log.showSignature would add the signature's report to each message.
rejected=0
for commit in "${commits[@]}"; do
	git log -1 --no-show-signature --format='commit %h %s' "${commit}"
	git log -1 --no-show-signature --format=%B "${commit}" >"${message}"
	if ! "${hook}" "${message}"; then
		short="$(git rev-parse --short "${commit}")"
		echo "::error::commit ${short} is not a Conventional Commit, or could not be checked"
		rejected=1
	fi
done

echo "title: ${title}"
printf '%s\n' "${title}" >"${message}"
if ! "${hook}" "${message}"; then
	echo "::error::the pull request's title is not a Conventional Commit, or could not be checked"
	rejected=1
fi
exit "${rejected}"
