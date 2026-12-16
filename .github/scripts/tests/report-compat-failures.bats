#!/usr/bin/env bats
# Tests for .github/scripts/report-compat-failures.sh.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

script="${BATS_TEST_DIRNAME:?}/../report-compat-failures.sh"
export GITHUB_SERVER_URL=https://github.com

lts_image='docker.cloudsmith.io/isc/docker/kea-dhcp4:3.0.6@sha256:aaaa'
lts_branch='renovate/docker.cloudsmith.io-isc-docker-kea-dhcp4-3.x'
stable_image='jonasal/kea-dhcp4:3.2.2@sha256:bbbb'
stable_branch='renovate/jonasal-kea-dhcp4-3.x'
pr_url='https://github.com/owner/repo/pull/9'
jobs_endpoint='repos_owner_repo_actions_runs_42_attempts_1_jobs'
issues_endpoint='repos_owner_repo_issues?state=all&per_page=100'

# A job named $1 whose step $2 ended with conclusion $3.
job() {
	jq -n -c --arg name "$1" --arg step "$2" --arg conclusion "$3" \
		'{name: $name, steps: [{name: "build the test", conclusion: "success"}, {name: $step, conclusion: $conclusion}]}'
}

# The run's jobs, as the jobs API lists them on the page file $1.
jobs_listed() {
	local page="$1"
	shift
	printf '%s\n' "$@" | jq -s -c '{jobs: .}' >"${FAKE}/${jobs_endpoint}${page}"
}

# The repository's issues, each given as <number>=<title>, on the page
# file $1.
issues_listed() {
	local page="$1"
	shift
	jq -n -c '[$ARGS.positional[] | capture("^(?<number>[0-9]+)=(?<title>.*)$") | .number |= tonumber]' \
		--args "$@" >"${FAKE}/${issues_endpoint}${page}"
}

# The gh issue call that reports Kea $1, one argument per line.
issue_opened_for() {
	printf '%s\n' issue create --repo owner/repo \
		--title "Kea $1 fails the compatibility check" \
		--body "The compatibility check fails against Kea $1 in ${pr_url}." \
		"" "Run: https://github.com/owner/repo/actions/runs/42" \
		"" "The run saved what each Kea answered, and its log, in its kea-replies-* artifacts; the fix adds a unit test that reproduces the failure from them."
}

lts_failed="$(job "compat (${lts_image})" "compatibility test" failure)"
lts_pull_failed="$(job "compat (${lts_image})" "pull Kea" failure)"
renamed_failed="$(job "compat / compat (${lts_image})" "compatibility test" failure)"
stable_passed="$(job "compat (${stable_image})" "compatibility test" success)"
report_skipped="$(job report "open an issue" skipped)"
lts_issue="$(issue_opened_for 3.0.6)"

@test "report-compat-failures: opens an issue for the Kea the branch moves" {
	# The update's own Kea failed its test: that is the break the issue tracks.

	# Arrange
	jobs_listed "" "${lts_failed}" "${stable_passed}" "${report_skipped}"
	issues_listed ""

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_logged issue-calls "${lts_issue}"
}

@test "report-compat-failures: opens no issue for a Kea the branch does not move" {
	# On a stable update the LTS line failing is not that update's break, so
	# it is not filed against that Kea; the pull request still fails.

	# Arrange
	jobs_listed "" "${lts_failed}" "${stable_passed}"
	issues_listed ""

	# Act
	run --separate-stderr "${script}" "${stable_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_output "Kea 3.0.6 failed, but ${stable_branch} does not move docker.cloudsmith.io/isc/docker/kea-dhcp4; no issue"
	assert_logged issue-calls ""
}

@test "report-compat-failures: a failed pull is not Kea's" {
	# Only the test step is Kea's failure: a registry or build failure before
	# it says nothing about the Kea.

	# Arrange
	jobs_listed "" "${lts_pull_failed}"
	issues_listed ""

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_output ""
	assert_logged issue-calls ""
}

@test "report-compat-failures: reads the run's jobs across pages" {
	# A run lists its jobs in pages; a failure on a later page counts too.

	# Arrange
	jobs_listed "" "${stable_passed}"
	jobs_listed .page2 "${lts_failed}"
	issues_listed ""

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_logged issue-calls "${lts_issue}"
}

@test "report-compat-failures: opens no second issue for a version" {
	# One issue per Kea version, open or closed, wherever it is listed: a
	# re-run or a second pull request for the same Kea adds nothing.

	# Arrange
	jobs_listed "" "${lts_failed}"
	issues_listed "" "3=Kea 3.0.5 fails the compatibility check" "4=Something else"
	issues_listed .page2 "7=Kea 3.0.6 fails the compatibility check"

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_output "issue #7 already reports Kea 3.0.6"
	assert_logged issue-calls ""
}

@test "report-compat-failures: a pull request with the title is not an issue" {
	# The issues listing holds pull requests too; only an issue reports the
	# version.

	# Arrange
	jobs_listed "" "${lts_failed}"
	jq -n -c '[{number: 5, title: "Kea 3.0.6 fails the compatibility check", pull_request: {}}]' \
		>"${FAKE}/${issues_endpoint}"

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_success
	assert_logged issue-calls "${lts_issue}"
}

@test "report-compat-failures: fails when the issue cannot be opened" {
	# A refused issue must fail the job, so the report is not lost silently.

	# Arrange
	jobs_listed "" "${lts_failed}"
	issues_listed ""
	echo 1 >"${FAKE}/issue-status"

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_failure 1
	assert_logged issue-calls "${lts_issue}"
}

@test "report-compat-failures: fails when a failed job names no image" {
	# The image is read from the job's name; a renamed job must stop the
	# report loudly rather than drop the failure.

	# Arrange
	jobs_listed "" "${renamed_failed}"
	issues_listed ""

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_failure 1
	assert_stderr --partial "names no Kea image"
	assert_logged issue-calls ""
}

@test "report-compat-failures: fails when the run's jobs cannot be read" {
	# An unreadable run must fail the job, not pass as "nothing failed".

	# Arrange: the jobs endpoint answers 404

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_failure
	assert_logged issue-calls ""
}

@test "report-compat-failures: fails when the issues cannot be read" {
	# Without the issue list a duplicate could be opened, so the script stops.

	# Arrange: the issues endpoint answers 404
	jobs_listed "" "${lts_failed}"

	# Act
	run --separate-stderr "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_failure
	assert_logged issue-calls ""
}

# Checks that a call with these malformed arguments is a usage error.
assert_report_usage_error() {
	echo "# report-compat-failures [$*]"
	# Arrange
	fresh

	# Act
	run --separate-stderr "${script}" "$@"

	# Assert
	assert_failure 2
	assert_logged issue-calls ""
}

@test "report-compat-failures: usage errors" {
	# The run id and attempt go into an API path.
	assert_report_usage_error "${lts_branch}" 42 1
	assert_report_usage_error "${lts_branch}" 42/x 1 "${pr_url}"
	assert_report_usage_error "${lts_branch}" 42 one "${pr_url}"
	assert_report_usage_error "${lts_branch}" 42 1 "${pr_url}" extra
}

@test "report-compat-failures: fails without GITHUB_SERVER_URL" {
	# The issue links the run, which needs the server's address.

	# Arrange
	jobs_listed "" "${lts_failed}"

	# Act
	run --separate-stderr env -u GITHUB_SERVER_URL "${script}" "${lts_branch}" 42 1 "${pr_url}"

	# Assert
	assert_failure 1
	assert_stderr --partial "GITHUB_SERVER_URL is not set"
	assert_logged issue-calls ""
}
