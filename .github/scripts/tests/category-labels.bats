#!/usr/bin/env bats
# The labels the category-label workflow accepts against the release notes'
# categories in .github/release.yml.

# shellcheck source-path=SCRIPTDIR source=helpers.bash
source "${BATS_TEST_DIRNAME:?}/helpers.bash"

github="$(CDPATH='' cd -- "${BATS_TEST_DIRNAME:?}/../.." && pwd)"

@test "category labels: the category-label workflow accepts exactly the release notes' categories, in order" {
	# The job holds its own copy of the list. A category added to the release
	# notes but not to the job would refuse every pull request labelled with
	# it; one only in the job would accept a label that the release notes
	# file under Other Changes, whatever its name says.

	# Arrange: every label a category names, in order, but the catch-all,
	# read from each category's labels list alone, so that no exclude list is
	# taken for one; and every line of the job's block-scalar labels input,
	# which runs until a line is indented no deeper than its key.
	categories="$(awk '/^  categories:/ { inside = 1; next }
		inside && /^  [^ ]/ { exit }
		inside && /^    - / { labels = 0 }
		inside && /^      labels:/ { labels = 1; next }
		inside && /^      [^ -]/ { labels = 0 }
		labels && /^        - / { sub(/^        - /, ""); gsub(/"/, "");
			if ($0 != "*") print }' "${github}/release.yml")"
	accepted="$(awk '/^ +labels: \|/ { match($0, /^ +/); key = RLENGTH; next }
		key && /^ *$/ { next }
		key { match($0, /^ */); if (RLENGTH <= key) exit; sub(/^ +/, ""); print }' \
		"${github}/workflows/category-label.yml")"

	# Act
	run diff <(printf '%s\n' "${categories}") <(printf '%s\n' "${accepted}")

	# Assert
	assert_success
	refute [ -z "${categories}" ]
}
