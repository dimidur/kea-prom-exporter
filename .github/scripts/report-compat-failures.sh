#!/usr/bin/env bash
# Opens an issue for a Kea update that fails the compatibility check, once
# per Kea version: docs/explanation/project.md, "Compatibility is checked
# against a real Kea".
#
# Usage:
#   .github/scripts/report-compat-failures.sh <branch> <run-id> <run-attempt> <pr-url>
#
# The run's compat jobs are named "compat (<image>)". A job counts only when
# its "compatibility test" step failed, since a failed build or pull is not
# Kea's, and only when its image is the one the branch moves: Renovate names
# that branch renovate/<dependency>-..., the dependency being the image
# without its tag, with each / written as -. A failure of another image's
# check is not this update's, so it opens nothing.
#
# Needs GH_TOKEN, GITHUB_REPOSITORY and GITHUB_SERVER_URL. Exit status: gh's
# when the run's jobs or the issues cannot be read or an issue opened; 1 when
# a failed job names no image, or an environment variable is not set; 2 on a
# usage error.
set -euo pipefail
shopt -s inherit_errexit

if [[ "$#" -ne 4 || ! "$2" =~ ^[0-9]+$ || ! "$3" =~ ^[0-9]+$ ]]; then
	echo "usage: $0 <branch> <run-id> <run-attempt> <pr-url>" >&2
	exit 2
fi
branch="$1"
run_id="$2"
attempt="$3"
pr_url="$4"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"
run_url="${GITHUB_SERVER_URL:?GITHUB_SERVER_URL is not set}/${repo}/actions/runs/${run_id}"

failed="$(gh api --paginate "repos/${repo}/actions/runs/${run_id}/attempts/${attempt}/jobs" \
	--jq '.jobs[] | select(any(.steps[]?; .name == "compatibility test" and .conclusion == "failure")) | .name')"

while read -r job; do
	if [[ -z "${job}" ]]; then
		continue
	fi
	if [[ ! "${job}" =~ ^compat\ \((.+)\)$ ]]; then
		echo "job '${job}' failed its compatibility test but names no Kea image" >&2
		exit 1
	fi
	image="${BASH_REMATCH[1]}"
	dependency="${image%%:*}"
	version="${image#*:}"
	version="${version%%@*}"
	if [[ "${branch}" != "renovate/${dependency//\//-}-"* ]]; then
		echo "Kea ${version} failed, but ${branch} does not move ${dependency}; no issue"
		continue
	fi

	title="Kea ${version} fails the compatibility check"
	# Listed rather than searched: the search index can lag behind an issue
	# opened moments ago. The listing holds pull requests too; they are not
	# issues.
	existing="$(gh api --paginate "repos/${repo}/issues?state=all&per_page=100" \
		--jq '.[] | select(has("pull_request") | not) | [.number, .title] | @tsv')"
	number="$(awk -F '\t' -v title="${title}" '$2 == title { print $1; exit }' <<<"${existing}")"
	if [[ -n "${number}" ]]; then
		echo "issue #${number} already reports Kea ${version}"
		continue
	fi
	gh issue create --repo "${repo}" --title "${title}" --body "$(printf '%s\n\n%s\n\n%s\n' \
		"The compatibility check fails against Kea ${version} in ${pr_url}." \
		"Run: ${run_url}" \
		"The run saved what each Kea answered, and its log, in its kea-replies-* artifacts; the fix adds a unit test that reproduces the failure from them.")"
done <<<"${failed}"
