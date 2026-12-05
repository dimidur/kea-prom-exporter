#!/usr/bin/env bash
# Coverage ratchet: the unit tests' statement coverage, per file and in total,
# held to the floors recorded in coverage-baseline.json, and never below the
# minimum. Why it is built this way: docs/explanation/project.md, "Coverage is
# held to a ratchet".
#
# The rules, and the settings' defaults, are in ratchet.jq beside this
# script, which commit-floors.sh loads too.
#
# The baseline is in step with a run when every file the run measured and the
# total have a floor, no floor is of a file that no longer exists or is
# exempt, and every floor lies between the minimum and the cap. A file with no
# statements is not in the run, and keeps its floor while it exists.
#
# Usage:
#   .github/scripts/coverage-ratchet.sh [check|sync|seed|bump|total] [--reuse]
#
# check   (the default) fail if the baseline is not in step with the run,
#         saying what sync would change, or if a file or the total is more
#         than 0.05 points below its floor or the minimum; never writes
# sync    bring the baseline in step with the run, writing it only if that
#         changes it, and saying what changed on stderr
# seed    overwrite the baseline from the current run
# bump    do what sync does, then raise the floors the current run clears by
#         more than the buffer; prints changed=true when that changed the
#         baseline, else changed=false, for GITHUB_OUTPUT, and what it
#         changed on stderr
# total   print only the run's total statement coverage, in percent,
#         rounded to 2 decimals; reads no baseline
# --reuse read the profile the last run wrote instead of running the tests,
#         so a CI job runs the tests once and reuses them for every mode;
#         without a profile, the tests run anyway, their output on stderr
#
# The profile is coverage.out at the repository root, or RATCHET_PROFILE.
# Exit status: 1 when check fails or the tests it runs fail, 2 on a usage
# error, 3 when the profile holds no statements, 4 when a mode that reads the
# baseline finds none, or one that is not a single JSON object. Needs bash 4.4
# or later.
set -euo pipefail
shopt -s inherit_errexit

usage="usage: $0 [check|sync|seed|bump|total] [--reuse]"
mode="${1:-check}"
reuse="${2:-}"
case "${mode}" in
check | sync | seed | bump | total) ;;
*)
	echo "${usage}" >&2
	exit 2
	;;
esac
if [[ -n "${reuse}" && "${reuse}" != "--reuse" ]]; then
	echo "${usage}" >&2
	exit 2
fi

scripts="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
root="$(CDPATH='' cd -- "${scripts}/../.." && pwd)"
baseline="${root}/coverage-baseline.json"
profile="${RATCHET_PROFILE:-${root}/coverage.out}"
current="$(mktemp)"
trap 'rm -f "${current}"' EXIT

if [[ "${reuse}" != "--reuse" || ! -f "${profile}" ]]; then
	echo "[ratchet] running the unit tests with coverage..." >&2
	(cd "${root}" && go test -count=1 -coverprofile="${profile}" ./... >&2)
fi
module="$(cd "${root}" && go list -m)"

# One line per file: path relative to the module, statements covered, total.
# A block can have more than one entry in a profile; it counts once, as
# covered if any of its entries has a hit.
summary="$(awk -v prefix="${module}/" '
	NR == 1 { next }
	{
		statements[$1] = $2
		if ($3 > 0) { hit[$1] = 1 }
	}
	END {
		for (block in statements) {
			file = block
			sub(/:[^:]*$/, "", file)
			if (index(file, prefix) == 1) { file = substr(file, length(prefix) + 1) }
			total[file] += statements[block]
			if (block in hit) { covered[file] += statements[block] }
		}
		for (file in total) { printf "%s %d %d\n", file, covered[file], total[file] }
	}
' "${profile}")"
if [[ -z "${summary}" ]]; then
	echo "[ratchet] ERROR: ${profile} holds no statements; the tests measured nothing." >&2
	exit 3
fi

# { files: {path: {statements}}, totals: {statements} }, in percent.
jq -Rn '
	[ inputs | split(" ") | { file: .[0], covered: (.[1] | tonumber), total: (.[2] | tonumber) } ]
	| { files: ( map({ (.file): { statements: (if .total == 0 then 100 else .covered * 100 / .total end) } })
	             | add // {} ),
	    totals: { statements: ((map(.covered) | add) * 100 / (map(.total) | add)) } }
' <<<"${summary}" >"${current}"

# ratchet runs jq with the ratchet's rules, ratchet.jq beside this script,
# loaded, and the arguments given.
ratchet() {
	jq -L "${scripts}" "$@"
}

# require_baseline fails the run unless the baseline is one JSON object.
require_baseline() {
	if [[ ! -f "${baseline}" ]]; then
		echo "[ratchet] ERROR: there is no ${baseline}; seed makes one." >&2
		exit 4
	fi
	if ! jq -e -s 'length == 1 and (.[0] | type) == "object"' "${baseline}" >/dev/null 2>&1; then
		echo "[ratchet] ERROR: ${baseline} is not one JSON object." >&2
		exit 4
	fi
}

# gone_files prints, as a JSON array, the files the baseline has floors for
# that the run did not measure and that no longer exist.
gone_files() {
	local path
	jq -r --slurpfile current "${current}" \
		'(.files // {}) | keys[] | select($current[0].files[.] == null)' "${baseline}" |
		while IFS= read -r path; do
			if [[ ! -e "${root}/${path}" ]]; then
				printf '%s\n' "${path}"
			fi
		done |
		jq -R -s 'split("\n") | map(select(. != ""))'
}

# updated_baseline prints { base, changes }: the baseline brought in step with
# the run, then put through the jq filter $1.
updated_baseline() {
	local gone
	gone="$(gone_files)"
	# shellcheck disable=SC2016 # the $ names are jq's, not the shell's
	ratchet -n --slurpfile current "${current}" --slurpfile base "${baseline}" --argjson gone "${gone}" \
		'include "ratchet"; ($base[0] | settings) as $s | ($current[0] | floored($s)) as $run
		| { base: $base[0], changes: [] } | sync($s; $run; $gone) | '"$1"
}

# write_baseline replaces the baseline with the base of $1, a { base,
# changes } document.
write_baseline() {
	jq -S '.base' <<<"$1" >"${baseline}.tmp"
	mv "${baseline}.tmp" "${baseline}"
}

# changes_of prints the changes of $1, a { base, changes } document, one per
# line, indented by $2.
changes_of() {
	# shellcheck disable=SC2016 # $indent is jq's, not the shell's
	jq -r --arg indent "$2" '.changes[] | $indent + .' <<<"$1"
}

ratchet_seed() {
	local seeded files totals previous='{}'
	if [[ -f "${baseline}" ]]; then
		require_baseline
		previous="$(cat "${baseline}")"
	fi
	# shellcheck disable=SC2016 # the $ names are jq's, not the shell's
	seeded="$(ratchet -n --slurpfile current "${current}" --argjson previous "${previous}" '
		include "ratchet"; ($previous | settings) as $s
		| { base: ($s + { files: {}, totals: {} }), changes: [] }
		| reduce ($current[0] | floored($s) | measures) as $measure (.;
			.base |= setpath($measure.at; $measure.value | floor_at($s)))
	')"
	write_baseline "${seeded}"
	files="$(jq '.files | length' "${baseline}")"
	totals="$(jq -c '.totals' "${baseline}")"
	echo "seeded ${files} files; totals ${totals}"
}

ratchet_sync() {
	local synced changes
	require_baseline
	synced="$(updated_baseline .)"
	changes="$(jq '.changes | length' <<<"${synced}")"
	if ((changes == 0)); then
		echo "coverage ratchet: the baseline is in step with the files of this run" >&2
		return
	fi
	write_baseline "${synced}"
	echo "coverage ratchet synced the baseline with the files of this run:" >&2
	changes_of "${synced}" "  " >&2
}

ratchet_check() {
	local synced changes shortfalls total
	require_baseline
	synced="$(updated_baseline .)"
	changes="$(changes_of "${synced}" "    ")"
	# shellcheck disable=SC2016 # the $ names are jq's, not the shell's
	shortfalls="$(ratchet -r --slurpfile current "${current}" \
		'include "ratchet"; (.base | settings) as $s | shortfalls($s; $current[0] | floored($s)) | join("\n")' <<<"${synced}")"
	if [[ -n "${changes}" || -n "${shortfalls}" ]]; then
		echo "coverage ratchet FAILED:"
		if [[ -n "${changes}" ]]; then
			echo "  the baseline is not in step with the files of this run; commit what coverage-ratchet.sh sync writes:"
			echo "${changes}"
		fi
		if [[ -n "${shortfalls}" ]]; then
			echo "${shortfalls}"
		fi
		exit 1
	fi
	total="$(ratchet_total)"
	echo "coverage ratchet OK total statements ${total}% (floors held)"
}

ratchet_total() {
	jq -r '.totals.statements * 100 | round / 100' "${current}"
}

ratchet_bump() {
	local updated changes
	require_baseline
	# shellcheck disable=SC2016 # $s and $run are jq's, not the shell's
	updated="$(updated_baseline 'raise($s; $run)')"
	changes="$(jq '.changes | length' <<<"${updated}")"
	if ((changes == 0)); then
		echo "coverage ratchet: nothing to update" >&2
		echo "changed=false"
		return
	fi
	write_baseline "${updated}"
	echo "coverage ratchet updated ${changes} floor(s):" >&2
	changes_of "${updated}" "  " >&2
	echo "changed=true"
}

"ratchet_${mode}"
