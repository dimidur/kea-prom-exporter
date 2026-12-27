# How the project is run

Why the repository, its checks and its releases work the way they do. Why
the metrics are shaped as they are is in
[the metrics explanation](metrics.md).

## Compatibility is checked against a real Kea

The unit tests run on captures from one Kea release, so what a new release
changes is exactly what they cannot see. The compatibility check
(`.github/workflows/compat.yml`) runs the exporter against a real Kea instead,
and holds it to the properties the exporter depends on rather than to
particular numbers.

- **Two lines.** ISC supports a long-term line for years and each stable line
  for about one, and a site that does not follow every stable release stays on
  the long-term one, so the check runs against both: ISC's LTS line, 3.0, and
  the latest stable. Each is pinned by digest as well as version, so the check
  is reproducible.
- **Which image.** The stable line runs `jonasal/kea-dhcp4`, the community
  image the exporter has always been checked against. It publishes no 3.0
  release after 3.0.3, so the LTS line runs ISC's own image, which ISC
  publishes on Cloudsmith.
- **How the pins move.** Renovate moves the stable pin to newer stable
  releases within 3.x, and the LTS pin within 3.0 only: a new LTS line, or
  Kea 4, is a decision to make, not an update to take.
- **When.** On the Renovate pull request that moves a pin, which tests the
  new Kea against current `main`; on a pull request that changes the check
  itself; and on one that changes `go.sum`, since a dependency update, the
  container library's included, can change what the check runs. Not on other
  pull requests: supporting a new Kea is a task of its own, and must not block
  unrelated work. Before every release, against each Kea the tagged tree pins,
  so a regression in the exporter cannot reach a release.
- **What a failure means.** On a Renovate pull request, a break the new Kea
  brings: the check opens an issue, and the fix comes with a unit test, so the
  corrected behaviour stays tested after the pin moves on. When the line the
  pull request does not move fails, the break is in `main`, not in the new
  Kea, so the pull request fails without an issue.
- **What it leaves out.** The Kea under test has no HA hook, so the HA
  metrics' values stay covered by the unit tests alone.
- **Failed allocations.** Kea reports a subnet's failure statistics only
  after its first failure, so one test starts a Kea of its own, fills its
  pools and sends it DHCPDISCOVER packets, to check which keys Kea counts a
  failure under and what keeps them, and that an exporter round exports
  each configured subnet's failures as Kea counts them, or 0 before it has.
  The test runs on a Kea of its own, since full pools would change the
  leases the other tests read.
- **Per-pool statistics.** Kea keys a pool's statistics by its pool-id,
  counts existing pools again on top when `subnet4-add` or `network4-add`
  adds a subnet or a shared network, and whenever it recounts leases counts
  each against the pool-id it stores rather than the pool its address is in.
  So one test starts a Kea of its own, with pools with and without a
  pool-id, and checks how adding, updating and deleting a subnet, adding a
  shared network, and a full reconfiguration leave them, and that an
  exporter round leaves out the per-pool gauges Kea counts again and exports
  them once Kea counts them right. Another gives pools in use a pool-id, and
  checks when Kea counts their leases under it and which lease the memfile
  database miscounts, since the documented steps for the per-pool export rest
  on both. Each of these Keas persists its leases, since a full
  reconfiguration of one that does not starts it with none.
- **A hook more, or none.** The subnet commands come from the `subnet_cmds`
  hook, which a site may or may not load, so one test starts the Kea with
  that hook and checks the subnet replies, and another starts it without and
  checks how Kea refuses them and what `config-get` gives instead. Each way
  is also read by a real exporter round: the exporter's own test starts Kea
  with the hook, as both pinned images ship it, and reads identity from
  `subnet4-list` and `subnet4-get`; the test without the hook runs a round
  that reads it from `config-get` and must export the same labels.
- **The tests start their own Kea.** Each runs a pinned image through
  testcontainers-go, so a run on a laptop and a run in CI start, check and
  remove Kea the same way, and a run that is killed leaves no container
  behind: Ryuk, the library's reaper, removes it. CI turns Ryuk off, since
  its runner is thrown away after the job and pulling the reaper would add a
  step that can fail where a failure is blamed on Kea.

## Coverage is held to a ratchet

Coverage that is only reported drifts down one untested branch at a time. The
ratchet (`.github/scripts/coverage-ratchet.sh`) holds every file, and the
total, to a floor that only rises, and never below a minimum. The minimum,
the cap and the buffer below are settings in `coverage-baseline.json`.

- **A minimum under every floor.** A floor protects the coverage a file once
  reached, so on its own it would take a file that arrived badly tested at
  its word. The minimum is what every file and the total must reach whatever
  their floors say: a new file is held to it in the change that adds it, and
  a floor recorded below it is lifted to it.
- **Floors with slack.** A floor sits a buffer below the coverage that set it
  and never above a cap. It catches a file losing its tests without demanding
  full coverage of every change; on a small file, a buffer of 2 points is
  less than one statement.
- **The application root is exempt.** `main.go` only hands the real
  operating system and build to `run`, so it holds no logic to test, and
  testing `main` itself would take a seam that exists only for the test,
  which production code never carries. It is listed in the baseline's
  `exempt`, which takes it out of the per-file floors; the total still
  counts it.
- **The floors are of the files that exist.** A change that adds a file,
  removes one, makes one exempt, or leaves a floor outside the minimum and the
  cap fails the check until it carries the baseline the ratchet's `sync`
  writes for it: the new file's floor, the removed or exempt file's dropped,
  the stray floor moved to the nearer bound. Otherwise a file moved or added
  would go unguarded until the next merge, a floor of a file that is gone or
  exempt would bind nothing, and a lowered cap would bind only floors raised
  after it. A file with no statements is not measured, and keeps its floor
  while it exists, as the bot below requires.
- **Only `main` updates them.** After a merge, `main` updates the floors once
  its test job is green, so an updated floor only ever reflects merged code.
  Apart from the `sync` a change that adds or removes a file carries, a pull
  request leaves the floors alone; editing them needs a strong reason, stated
  for review. The check itself never writes the baseline, so what a change
  carries is what was reviewed.
- **A bot commits the updated floors.** `main` accepts only commits that passed
  the required checks, which a commit made by the run cannot have yet. A
  dedicated GitHub App, with no permission beyond the repository contents,
  commits the new `coverage-baseline.json` with `[skip ci]`. It may bypass
  only the required checks: deletion, force-pushes and unsigned commits are
  refused by a ruleset with no bypass at all. It commits through the GraphQL
  `createCommitOnBranch` mutation rather than `git push`: GitHub signs such
  commits, and the mutation takes no author, so a request authenticated as
  the app gets a verified bot signature ([mutation][create-commit],
  [bot signatures][bot-signatures]). Its key is a secret of an environment
  only `main` may use, and its token is minted in a job of its own, so no
  other branch's workflow and no code the tests run can reach it.
- **Only a ratchet is committed.** The updated floors come from the test job,
  which runs the dependencies' code, so before committing them the bot's job
  holds them to the same rules the ratchet writes floors by
  (`.github/scripts/ratchet.jq`, which both load), against the baseline at
  the measured commit: nothing but the floors changed, nothing kept lost a
  floor, no floor fell or rose past the cap, a new one starts at the minimum
  or above, and a file gained or lost its floors only as it came or went.
  Rules written twice drift, and at this boundary a looser copy is a way past
  it. The bot takes nothing else from the test job, so the job cannot claim a
  file is gone.
- **A rejected commit fails the run.** The one rejection tolerated is `main`
  having moved on during the run, since the run for that merge updates the
  floors. Any other would leave the floors stale with nothing to show for it.
- **The badge shows measured coverage,** since a floor only says how far
  coverage may fall. How it is published: "The badges are committed by CI".

[create-commit]: https://docs.github.com/en/graphql/reference/commits#mutation-createcommitonbranch
[bot-signatures]: https://docs.github.com/en/authentication/managing-commit-signature-verification/about-commit-signature-verification#signature-verification-for-bots

## The badges are committed by CI

GitHub shows a README image from another site through its image proxy, which
gives up after about four seconds ([shields#1568][shields-1568]). A badge
service such as shields.io renders a dynamic badge on request and caches it
for minutes, so the first view after each expiry waits on the service's own
fetch and often misses that limit; the badge then shows as broken until a
reload. An image GitHub serves itself, from `raw.githubusercontent.com`, does
not pass through the proxy at all.

So CI commits the version and coverage badges as SVG files to the `badges`
branch, which holds only them and a README saying what the branch is for,
and from which the README links them (`.github/scripts/badge.sh`). Each SVG is
shields.io's static badge, fetched in CI, where no proxy is waiting on it.
Fetching rather than drawing with a third-party action means no third-party
action runs in the job that holds the write token, so fetching and
committing share one step. The SVG is the one input CI does not pin, so it
is committed only while it is badge-sized, has an SVG root and holds no
script, embedded HTML, link or event handler.

Whether a badge may be published, and for the version what it shows, is
read from GitHub in that step, never handed down by an earlier job, so a
re-run of a failed job, however late, commits nothing stale:

- **Coverage** is the figure the run measured for its own commit, committed
  only while that commit is still `main`'s newest, so of two merges finishing
  out of order the older does not replace the newer one's figure.
- **Version** is the repository's Latest release, read once the release run
  has created its release, after the images are on Docker Hub. It follows
  the choice of Latest rather than making one of its own, and a failure there
  holds back nothing of the release.

A branch rather than GitHub Pages, which replaces the whole site with each
deploy, so that whichever run deployed would have to regenerate the other's
badge too. GitHub signs the commits, made through the same GraphQL mutation
as the coverage floors. Each is made against the branch head read before the
source, and GitHub refuses it once anything else has been committed; the
retry reads both again. Both sources only move forward, so the badge left on
the branch never shows the older of two runs racing. Made with the
workflow's own token, the commits start no workflow.

The README of v0.3.1 reads a shields.io endpoint file on GitHub Pages
instead. That site is still served but no longer updated, so that README
shows the coverage it last held, and Pages stays enabled for it.

Docker pulls is a count only Docker Hub has, so it stays a shields.io badge;
its six-hour cache makes a miss rare.

[shields-1568]: https://github.com/badges/shields/issues/1568

## Only the highest release names the latest

A release that is not the highest stable one, such as a patch to an older
line, is published like any other: its own image tag, release notes. It
moves nothing that names the latest release: the image's `latest` tag, the
Docker Hub overview, GitHub's Latest release, and so the version badge,
which shows it. These would otherwise follow whichever release came last, so
the newest line would appear to step back. In the same way, a release moves
its minor line's tag only if it is the highest in that line.

Each step that moves the image tags, the overview or the Latest release
decides immediately before it does, from the stable tags pushed by then, so
re-running a failed job decides afresh rather than reusing an answer from
before a higher release; the version badge follows the Latest release. It
compares against the tags rather than the releases: a tag exists from the
moment it is pushed, while its release appears only once its run has
published, so two releases pushed close together still see each other. The
same holds for a stable tag whose run never publishes: it still holds back
every lower release.

For the image, that means building and pushing the version tag alone, then
deciding, then moving `latest` and the minor line's tag onto the pushed
version without rebuilding (`.github/scripts/tag-image.sh`). Deciding before
the build would leave the build's minutes between the decision and the move,
long enough for a higher release to move `latest` first and be overwritten.

## Commits follow Conventional Commits

A commit's type says what kind of change it is before its diff is read, and a
pull request's title becomes its line in the release notes. One script
(`.githooks/commit-msg`) checks both, with one config. As a git hook it
rejects a commit's message before the commit exists. In CI it runs again on
every commit a pull request adds, and on the title, which exists only there
(`.github/scripts/check-pr-commits.sh`); that catches what never passed the
hook, such as a fresh clone, Renovate or a commit made on GitHub.

The checker is the Go port of commitlint: a handful of dependencies, no
repository to open, and its own list of messages to let through. The hook
works around its input habits, such as reading stdin before the file it is
named, and the comments beside each workaround say how; canary tests in
`.github/scripts/tests/commitlint/` fail once a new commitlint drops a habit,
so that its workaround can go with it. The hook judges a message as git stores it
without an editor, since git runs it before it strips an editor's comments
and gives it no sign of whether it will. conform, the other Go checker, was
tried and dropped: it opens the repository through go-git, which refuses
partial clones and sparse checkouts, has no list of messages to let through,
and brings several times the dependencies. Node's commitlint would bring Node
and a lockfile into the repository, and the Python and Rust checkers a
runtime or an installer of their own.

commitlint is a Go tool that `tools/go.mod` pins, a module of its own so that
its dependencies stay out of the exporter's. `go tool` builds the pinned
version on first use, keeps it in go's build cache for each platform, and
builds again when the pin moves, so a Renovate update reaches every clone
with its next commit; go is needed at every commit. `go run` at a version
would ask the module proxy on every run, and so refuse every commit offline.

The specification limits no lengths. Headers may run to 100 bytes, as
commitlint's conventional preset allows 100 characters, and Renovate's
titles fit; the Go port counts bytes. Bodies have no line limit, since
dependency updates quote long URLs. A type is spelled as the config lists it,
in lower case: the specification allows any case, but commitlint does not.

A merge's own message is never checked, since CI lists no merge commits: the
hook lets through the merge git is recording, and a merge amended with its
message unchanged. git gives the hook no sign of amending, so
`git commit -C HEAD` on a merge passes the hook too, and CI judges the commit
it makes. The hook decides from git's state rather than from the subject's
wording, so that a commit is judged as CI will judge it: a merge in words of
its own passes, and an ordinary commit worded like a merge does not. A
message headed as git heads a revert or a reapply, `Revert "<subject>"` or
`Reapply "<subject>"`, is let through, whoever wrote it. commitlint's own
wider list of exemptions is off, so a `fixup!`, `squash!` or `amend!` commit
is rejected like any other, since `main` takes merge commits and would keep
it as it is.

Every pull request also carries one category label, by which GitHub sorts
the release notes. A ruleset cannot require a label, so a check fails
without one, for the ruleset to require.
