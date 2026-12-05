# The coverage ratchet's rules: docs/explanation/project.md, "Coverage is held
# to a ratchet". coverage-ratchet.sh applies them to a run of the tests, and
# commit-floors.sh holds the floors a job that runs untrusted code wrote to
# them, so both load this module and neither restates a rule.
#
# One reason to change: what the ratchet allows a floor to be.
#
# A coverage document, a run's or a baseline's, is
# { files: {path: {measure: percent}}, totals: {measure: percent} }; a
# baseline also holds its settings. Rules that change a baseline work on
# { base, changes }, and list what they did in changes.

# settings are the baseline's settings, each with its default when the
# baseline has none: a floor is min(coverage - buffer, cap), never below
# minimum, and a file in exempt has none. exempt is for an application root,
# which holds wiring and no logic, so it has nothing a test could check
# without a seam built for tests.
def settings:
	{ cap: (.cap // 95), buffer: (.buffer // 2), minimum: (.minimum // 80), exempt: (.exempt // []) };

# exempt is whether the path in the input is exempt under settings $s.
def exempt($s): . as $path | $s.exempt | index($path) != null;

# floored is the input, a run, without the files exempt under settings $s:
# what the ratchet holds to floors. The total still counts every file.
def floored($s): .files |= with_entries(select(.key | exempt($s) | not));

# tolerance is how far below a floor coverage may be and still hold it: the
# rounding of a percentage to 2 decimals, not a lost test.
def tolerance: 0.05;

def round2: . * 100 | round / 100;

# measures lists each measure of a coverage document: where its floor sits in
# a baseline, the name it is reported under, and its value.
def measures:
	((.files // {}) | to_entries[] | .key as $path | .value | to_entries[]
		| { at: ["files", $path, .key], name: "\($path) \(.key)", value })
	, ((.totals // {}) | to_entries[]
		| { at: ["totals", .key], name: "TOTAL \(.key)", value });

# floor_at is the floor that coverage of the input sets under settings $s.
def floor_at($s): [ ([. - $s.buffer, $s.cap] | min), $s.minimum ] | max | round2;

# required is the coverage the input, a recorded floor or null, asks for.
def required($s): [ (. // 0), $s.minimum ] | max;

# sync brings the base in step with $run, a floored run: each measure of the
# run without a floor gets its floor, the floors of the files in $gone and of
# exempt files are dropped, and a floor outside the minimum and the cap is
# moved to the nearer one.
def sync($s; $run; $gone):
	reduce ((.base.files // {}) | keys[] | select(exempt($s))) as $path (.;
		.base.files |= del(.[$path]) | .changes += ["exempt \($path)"])
	| reduce ($run | measures) as $measure (.;
		if (.base | getpath($measure.at)) == null
		then ($measure.value | floor_at($s)) as $floor
			| .base |= setpath($measure.at; $floor)
			| .changes += ["onboard \($measure.name) -> \($floor)%"]
		else . end)
	| reduce $gone[] as $path (.;
		.base.files |= del(.[$path]) | .changes += ["prune \($path)"])
	| reduce (.base | measures | select(.value < $s.minimum)) as $measure (.;
		.base |= setpath($measure.at; $s.minimum)
		| .changes += ["lift \($measure.name) \($measure.value)% -> \($s.minimum)%"])
	| reduce (.base | measures | select(.value > $s.cap)) as $measure (.;
		.base |= setpath($measure.at; $s.cap)
		| .changes += ["cap \($measure.name) \($measure.value)% -> \($s.cap)%"]);

# raise raises each floor that $run clears by more than the buffer, to the
# floor the run's coverage sets.
def raise($s; $run):
	reduce ($run | measures) as $measure (.;
		($measure.value | floor_at($s)) as $candidate
		| (.base | getpath($measure.at) // 0) as $old
		| if ($measure.value > $old + $s.buffer and $candidate > $old)
		  then .base |= setpath($measure.at; $candidate)
		       | .changes += ["raise \($measure.name) \($old)% -> \($candidate)%"]
		  else . end);

# shortfalls lists each measure of $run below what its floor in the base
# requires, as the line check prints for it.
def shortfalls($s; $run):
	.base as $base
	| [ $run | measures
	    | .at as $at | ($base | getpath($at) | required($s)) as $floor
	    | select(.value + tolerance < $floor)
	    | "  \(.name) \(.value | round2)% < required \($floor)%" ];

# permitted is whether the input, floors a job wrote, may replace $old, the
# baseline committed where they were measured. Everything but the floors is
# as it was; every total is kept, and every measure of a file that is kept;
# each floor is a number no lower than the one it replaces, or the minimum
# for a new one, and no higher than the cap or the one it replaces; and
# something changed. Whether an added or dropped file exists is the caller's
# to check, beside the baseline. jq orders null and booleans below every
# number and strings, arrays and objects above, so the bounds admit numbers
# alone, and `and` stops at the first false, so a later test never meets a
# shape an earlier one refused.
def permitted($old):
	. as $new
	| ($old | settings) as $s
	| type == "object"
	and (.files | type) == "object" and (.totals | type) == "object"
	and all(.files[]; type == "object")
	and del(.files, .totals) == ($old | del(.files, .totals))
	and ((($old.totals // {}) | keys) - (.totals | keys)) == []
	and all(($old.files // {}) | to_entries[];
		$new.files[.key] as $now
		| $now == null or ((.value | keys) - ($now | keys)) == [])
	and all(measures;
		.value as $floor | .at as $at | ($old | getpath($at)) as $before
		| $floor >= ($before // $s.minimum) and $floor <= ([$s.cap, ($before // 0)] | max))
	and $new != $old;
