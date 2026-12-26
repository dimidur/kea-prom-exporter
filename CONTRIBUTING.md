# Contributing

Thanks for looking. The job here is narrow: turn what Kea's control socket
reports into Prometheus metrics, with HA state as the part that matters most.

## Reporting a problem

Include:

- your **Kea version** (`kea-dhcp4 -V`, or `version-get` against the control socket)
- whether the **HA hook** is loaded: without it `kea_dhcp4_ha_enabled` is 0
  and every other HA metric is absent, which can look like "the metrics are
  missing"
- the exporter's log output at `--log-level=debug`, which names, once each,
  every statistic or `status-get` field the exporter cannot read
  ([configuration](docs/reference/configuration.md)); that is usually the
  explanation for a metric you expected but didn't get

Which control command failed shows in `kea_command_up` and
`kea_scrape_errors_total`, and when a failure sets `kea_up` to 0 is in the
[metrics reference](docs/reference/metrics.md). If the exporter is up but a
*specific* metric is absent, either Kea left the value out, which the
metrics reference marks as **absent**, or the exporter could not read it:
`kea_exporter_unhandled_statistics` or `kea_exporter_unhandled_status_fields`
always counts that, and the debug log says which.

## Development

The `go` line in `go.mod` is the one place the Go version is chosen, down to
the patch: CI installs it and the image build compiles with it. The `go` line
in `tools/go.mod` must equal it, as `go test` checks. The `golang` base
tag in the `Dockerfile` only bootstraps that build and is updated on its own; it
does not need to match. With the default `GOTOOLCHAIN`, an older local Go
downloads the `go.mod` version, so expect a download on your first build. A
newer local Go runs as itself, and `go test` fails on it; run with
`GOTOOLCHAIN=go<version>` in that case.

```bash
go mod tidy   # CI runs this and fails if it produces a diff
go vet -tags compat ./...
go test -race ./...
go build -o kea-prom-exporter .
```

CI additionally runs formatting, lint and security checks, listed in `ci.yml`.
Every one is expected to be silent; please keep them that way rather than
adding suppressions, unless the finding is genuinely a false positive, in which
case annotate it, stating the reason in the annotation itself.
Their versions are pinned under `.github/`; when reproducing a CI failure
locally, run the pinned version rather than `@latest`.

A change that drops statement coverage below a floor in
`coverage-baseline.json`, or any Go file with statements, other than an
exempt one, or the total below the baseline's `minimum`, fails; add tests
rather than lower a floor.
`.github/scripts/coverage-ratchet.sh` runs the same check locally. A change
that adds, removes or moves a Go file with statements also fails it until the
baseline matches: run `.github/scripts/coverage-ratchet.sh sync` and commit
what it writes with the change.

`main.go`, the application root, is exempt
([why](docs/explanation/project.md#coverage-is-held-to-a-ratchet)), so it
holds wiring only: logic belongs in `run.go` or a package under `internal/`,
where its tests can reach it. Production code never carries
anything that exists only for a test, such as a variable a test swaps.

A log record, an error or the usage output never carries a secret's value or
where it is kept, such as a password file's path. Name the secret by its flag
or environment variable instead, and hold it behind a pointer in a type that
embeds `redact.Marker`, as `kea.Password` does. A failed reply is reported by
its status or result code, never by the text Kea sent with it.

Logic that decides what CI commits or publishes lives in `.github/scripts/`,
not in a workflow, so that it can be tested; a workflow only chooses, by event,
branch or tag, which runs get to call it. A change to a script there comes with
tests in `tests/` beside it, in the bats file named after it, against the fakes
in `fakes/` rather than the network. `.github/scripts/test-scripts.sh` runs
them as CI does, fetching the pinned bats on first use; it needs git, jq and
ssh-keygen.

So does a change to the git hook in `.githooks/`. A change to
`.commitlint.yaml` comes with the messages it newly accepts or rejects in
`.github/scripts/tests/commitlint/commit-messages.bats`, which runs the real
commitlint, with Go, and the network the first time, to build it:
`.github/scripts/test-scripts.sh .github/scripts/tests/commitlint`.

## Tests without a Kea instance

`internal/kea/keatest/testdata/` holds **real** replies captured from a live
Kea, and `keatest` hands them to tests; captures of a production Kea have their
hostnames replaced. That is deliberate: parsing real output is what this
exporter gets wrong if it gets anything wrong, and hand-written JSON tends to
encode the author's assumptions rather than the daemon's behaviour.

Before constructing or editing one, read
[docs/explanation/metrics.md](docs/explanation/metrics.md): it says what the
exporter relies on in Kea's output.

If you add support for statistics that the existing fixtures don't contain,
please add a fixture captured from a real Kea rather than composing one by hand.

Lease pages (`lease4-get-page` replies) are captured from the compatibility
check's Kea only, which holds just the leases the check seeds: a page from a
real network lists its clients' MAC addresses and hostnames. So are replies
about subnets and the configuration: `config-get` returns a whole
configuration, with any secret it holds. The check saves its replies to its
artifacts, as
[Tests against a real Kea](#tests-against-a-real-kea) describes.

There is one carve-out, and it is narrow. Some statistics only appear once
something has gone wrong (the per-subnet allocation failures appear only after
a lease request fails), and inducing that on a production DHCP server to take
a capture is not reasonable.
`internal/kea/keatest/testdata/statistic-get-all-with-failures.json` covers
those. It is *derived from* the real capture rather than written from
scratch: the same sample shape, with the per-subnet allocation-failure keys
added and counters raised to values that keep the exporter's invariants: both
allocation-failure partitions sum to the same total, and the drop reasons sum
to the drop total. It does not satisfy every constraint Kea has: it counts
failures in both scopes for its one subnet, which one Kea configuration would
not, so the tests that read it expect one subnet with failures in both
scopes. Do not extend it: the compatibility check now causes allocation
failures on a Kea of its own and saves its replies, so take a capture with
failures from its artifacts, as
[Tests against a real Kea](#tests-against-a-real-kea) describes. Do not
hand-write a fresh document either, because the failure mode is exactly the
one this section warns about: a fixture that encodes what you believe
instead of what the daemon does.

The same carve-out covers
`internal/kea/keatest/testdata/status-get-partner-down.json`, derived from the
standby capture, and the inline `status-get` payloads in the HA tests of
`internal/collect/`, for HA topologies that cannot be captured either: a downed
partner, a backup server, and a hub with several relationships. **Check them
against what Kea accepts before trusting them**: a payload the daemon would
reject makes a test that passes while proving nothing. These constraints are
enforced at config time, not in the `status-get` response:

- Server names must be unique across *all* relationships.
- More than one relationship requires *every* one to be hot-standby.

Fields of one partner also have to agree, as Kea writes them. What Kea writes
in the counts, the clock skew and the scopes, and when, is in the metrics
explanation, under
[Which peer counts failure detection](docs/explanation/metrics.md#which-peer-counts-failure-detection),
[Partner metrics before Kea has a partner state](docs/explanation/metrics.md#partner-metrics-before-kea-has-a-partner-state)
and [Scopes served](docs/explanation/metrics.md#scopes-served); a payload
follows those, and also these:

- With the partner in touch, `communication-interrupted: true` needs an `age`
  of at least `max-response-delay` divided by 1000 and rounded down (60 by
  default).
- Both halves' `system-time` are set and nulled with `clock-skew`.
- `in-touch` is false only before the first heartbeat result, with the local
  half serving no scopes, usually `waiting` (`in-maintenance` if the partner
  sent `ha-maintenance-notify`);
  after a failed heartbeat the partner is in touch and `unavailable`.
- Kea keeps each name in `last-scopes` once, drops empty ones, and lists them
  sorted.
- The local `scopes` are, by default, this server's own name when it is a
  primary or a secondary, and every primary's and secondary's name on
  failover.
- A peer in `terminated` keeps the partner's `clock-skew` as last heard, as it
  does the state and scopes, with communication interrupted once
  `max-response-delay` has passed.

Shape a new HA payload on the hub-and-spoke example in the Kea Administrator
Reference Manual (ARM) and satisfy yourself the daemon would accept it.

The carve-out also covers `status-get` payloads for health states a healthy
server never shows, such as sockets that failed or a service held disabled.
Build each with `keatest.DerivedArguments`, from a live capture, editing only
the field under test in place, and give it the shape Kea's own source writes
for that field.

## Tests against a real Kea

The compatibility tests are built only with `-tags compat`. Each starts the
Kea that `KEA_IMAGE` names in Docker and removes it when the test ends, as
the `compat` workflow does; the workflow's matrix pins one image per
supported Kea line. To run them against each:

```bash
(for image in $(grep -o -E '[a-z0-9./-]+/kea-dhcp4:[^ ]+' .github/workflows/compat.yml); do
  KEA_IMAGE=$image go test -tags compat -run '^TestARealKea' -count=1 -v . || exit
done)
```

Where Docker needs root, add `-exec 'sudo --preserve-env=KEA_IMAGE'`, so only
the test binary runs as root. To keep Kea's replies and log, add
`-artifacts -outputdir "$(mktemp -d)"`; leaving `-outputdir` out would put a
root-owned `_artifacts/` in the working tree when the test runs as root.

Mapping a statistic listed in `UnmappedStatistics`, in
`internal/collect/collecttest/unmapped_statistics.go`, means removing it from
that list in the same change.

A fix for a break the check found comes with a unit test that reproduces it,
built from the replies the failing run saved in its `kea-replies-<version>`
artifact.

## Documentation

The docs follow Diataxis: each file holds one kind of text, and the kind
picks its place.

- **How-to** (steps toward a reader's goal) goes in `docs/how-to/`.
- **Reference** (every metric, label and flag) goes in `docs/reference/`.
- **Explanation** (why it is built this way) goes in `docs/explanation/`:
  [metrics.md](docs/explanation/metrics.md) for the metrics and what in Kea's
  output they rely on, not how Kea works inside;
  [project.md](docs/explanation/project.md) for how the repository, its
  checks and its releases work. Code and test comments point to a heading
  there rather than repeat it.
- **README.md** is the landing page: what this is, its status, the quick
  start and links into `docs/`.

README.md is also the Docker Hub overview, published from the highest stable
release. Write its relative links inline,
`[text](docs/explanation/metrics.md)`: a reference-style or HTML link stays
relative there and breaks. Keep it well under 25,000 bytes, Docker Hub's
limit, past which it is cut short.

## Test style

Every test opens with a comment stating the behaviour under test and why it is
worth pinning, then uses `// Arrange` / `// Act` / `// Assert` section markers.
Keep both: the comment says why the test exists, the markers say where to look.

```go
func TestSomething(t *testing.T) {
    // Why this matters, in one or two lines.

    // Arrange
    collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))

    // Act
    families := promtest.Gather(t, collector)

    // Assert
    if len(families) == 0 { ... }
}
```

Table-driven tests mark the sections inside the subtest, where the acting
happens, not around the table literal. The bats tests in
`.github/scripts/tests/` follow the same style, with `# Arrange` markers; a
table's rows are calls to a helper that holds the markers.

A test that cannot fail is worse than no test. When adding one, make it fail
first: break the code it guards and watch it go red.

Fakes and fixtures that tests in more than one package use live in a package
named after what they support, with `test` appended, such as
`internal/kea/keatest`, and with tests of their own. Only such a package may
have a name ending in `test`: CI refuses a binary that imports one.

## Things worth knowing before changing the collector

- **A new metric starts where its value is read:** a statistic with an entry
  in one of the tables in
  [`internal/collect/statistics_mapping.go`](internal/collect/statistics_mapping.go),
  whose comments list the code it also needs; a `status-get` field in the
  `status_*.go` files of [`internal/collect`](internal/collect), or its
  `ha*.go` files for the HA list.
  Either way it also needs an entry in `metricContract`, with its type, and a
  row in [docs/reference/metrics.md](docs/reference/metrics.md).
- **`Collect` can run concurrently.** The Prometheus collector contract allows
  it, and overlapping scrapes here each run a round of their own at once.
  Per-collector state must be safe under that, and a test that runs scrapes
  at once must pass under `-race`. What one command's reply decides about
  another command's metrics is passed within the scrape, never kept between
  scrapes: overlapping scrapes would decide by each other's replies. A cache
  that one round at a time fills, under a hold, and publishes whole may be
  kept between scrapes, with how far its filling has got: a round reads it
  whole or not at all.
- **`Collect` must not start goroutines.** A panic inside `Collect` fails that
  scrape; a panic on a goroutine it starts is not recovered and kills the
  exporter.
- **Unknown statistics must never fail a scrape.** They are logged once and
  skipped. A Kea release that adds statistics should cost you *missing* metrics,
  never *no* metrics.
- **Per-pool statistics are not exported.** A test guards this against a fixture
  that really does contain them. Why they are a breakdown of the per-subnet
  ones is in
  [docs/explanation/metrics.md](docs/explanation/metrics.md#totals-of-other-series-are-not-exported).
- **Metric names are an API.** Renaming one breaks dashboards and alerts
  downstream, so treat it as a breaking change.
- **A scrape reads in order of importance, the long reads last.** A command
  that says whether Kea is healthy runs before one that adds detail. A read
  that can go on in a later scrape is returned from `Scrape` as a
  `pagedRead`, one call per `readNext`, never looped in `Scrape`, so the
  round runs it after every command that cannot wait. Why is in
  [docs/explanation/metrics.md](docs/explanation/metrics.md#the-order-a-scrape-reads-in).

## Pull requests

Every commit a pull request adds but its merges, made with the hook or
without it, and the pull request's title follow
[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/), by the
rules in `.commitlint.yaml`. Once per clone, enable the hook that checks each
commit as you make it; it needs Go, as the build does, and replaces any hooks
of your own in `.git/hooks`, which then no longer run:

```bash
git config core.hooksPath .githooks
```

`fixup!`, `squash!` and `amend!` commits are refused too: give each commit a
message of its own, and rework one with `git rebase -i` rather than
`git commit --fixup`.

A pull request carries exactly one of the category labels in
`.github/release.yml`, by which the release notes are sorted:
`documentation` for a change to docs alone, and `maintenance` for anything
else that is not a fix, a feature, a dependency update or a breaking change.
Without the rights to label it, name the category in its
description, and whoever merges it applies the label. The `category-label`
check fails until it has one; Renovate labels its own.

## Releases

Maintainer only: a release is cut by tagging `vX.Y.Z`. Before tagging a
stable release, move the README's quick start to its version: the quick start
holds the only release version in the docs, and the release publishes that
README as the Docker Hub overview.

A release runs the workflows and scripts of the commit it tags, so tag a
patch to an older line on a commit that carries `main`'s current `.github/`:
older copies move `latest` back to it. For the same reason, once a higher
release exists, do not re-run or dispatch the release of v0.3.1 or an earlier
tag.

Re-run a failed release rather than tagging past it: its tag holds back
every lower release until it publishes
([docs/explanation/project.md](docs/explanation/project.md#only-the-highest-release-names-the-latest)),
and the release-tags ruleset lets only the maintainer delete a tag.

## License

Contributions are accepted under the [MIT License](LICENSE).
