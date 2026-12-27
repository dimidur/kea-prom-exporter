# kea-prom-exporter

[![CI](https://github.com/dimidur/kea-prom-exporter/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/dimidur/kea-prom-exporter/actions/workflows/ci.yml?query=branch%3Amain)
[![Version](https://raw.githubusercontent.com/dimidur/kea-prom-exporter/refs/heads/badges/version.svg)](https://github.com/dimidur/kea-prom-exporter/releases/latest)
[![Docker pulls](https://img.shields.io/docker/pulls/dimidur/kea-prom-exporter?label=docker%20pulls)](https://hub.docker.com/r/dimidur/kea-prom-exporter)
[![Coverage](https://raw.githubusercontent.com/dimidur/kea-prom-exporter/refs/heads/badges/coverage.svg)](docs/explanation/project.md#coverage-is-held-to-a-ratchet)
[![Tested with Kea](https://img.shields.io/badge/tested%20with%20Kea-3.2.1-blue)](docs/explanation/project.md#compatibility-is-checked-against-a-real-kea)
[![Tested with Kea LTS](https://img.shields.io/badge/tested%20with%20Kea%20LTS-3.0.5-blue)](docs/explanation/project.md#compatibility-is-checked-against-a-real-kea)

Prometheus exporter for **ISC Kea DHCP 3.x**, written in Go.

Surfaces lease-pool utilisation, packet counters and, the reason this exists,
**HA peer state**, so a failed-over or partner-down DHCP cluster is visible in
Prometheus and alertable like anything else.

It can also export each lease in use, with the client's MAC address, client
identifier and hostname, read from Kea a page at a time. That export is off
by default: when on, `/metrics` carries those identifiers for every lease
it exports ([how](docs/how-to/run.md#export-leases)).

Each subnet's prefix, shared network and chosen user-context values can be
exported too, also off by default. Without Kea's `subnet_cmds` hook they are
read from `config-get`, Kea's whole configuration, secrets included
([how](docs/how-to/run.md#export-subnet-identity)).

The capacity, use and lease counters of each subnet's pools are a third
export, also off by default
([how](docs/how-to/run.md#export-per-pool-statistics)).

## Status

**Early, but working.** Verified end-to-end against **both nodes** of a live
**Kea 3.2.1** hot-standby HA pair: every metric in the
[metric reference](docs/reference/metrics.md) returns real data, apart from
the lease and subnet identity exports and part of the per-pool one. These
paths are not exercised against real hardware:

- **The lease export** runs in CI against the compatibility check's Kea,
  which has no HA, so the `active` export's choice by HA scope is covered by
  constructed `status-get` payloads only.
- **The subnet identity export:** CI checks the compatibility check's Kea
  answers its commands as it needs, with the `subnet_cmds` hook and without
  it, and runs an exporter round against the Kea without it.
- **The per-pool export's declined gauge and counters.** Its capacity and
  assigned gauges were checked on both nodes of the pair, after a pool in use
  was given a pool-id and the configuration loaded a second time. The whole
  export runs in CI against the compatibility check's Kea, after a
  `subnet4-add` has counted its pools again and once Kea counts them right.
- **Multiple HA relationships** (hub-and-spoke) need a topology this project
  has no lab for; they are covered by constructed `status-get` payloads only,
  shaped to the example in the Kea Administrator Reference Manual (ARM).

Every statistic each supported Kea reports is exported or deliberately not
exported; what comes next is on the roadmap.

Unit tests run mostly against **response fixtures captured from that same live
Kea**, so the parser is pinned to the shape Kea actually emits, including the
per-pool statistic dimension introduced in 3.x. Where a state cannot be
captured without breaking a production DHCP server, it is captured from the
compatibility check's own Kea (allocation failures, and pools after a
`subnet4-add` and after a full reconfiguration), or, for an HA topology that
Kea does not run (a downed partner, a hub), the payload is constructed, and
CONTRIBUTING says how those are derived.

### Supported Kea versions

Two Kea lines, each checked against a real Kea in CI:

- the latest stable **3.x** release, currently tested against **Kea 3.2.1**;
- ISC's long-term support line, **3.0**, currently
  tested against **Kea LTS 3.0.5**.

How CI checks them, and why, is in
[docs/explanation/project.md](docs/explanation/project.md#compatibility-is-checked-against-a-real-kea).
How long ISC supports each line is in [ISC's support policy][isc-versions].

Stable means an even minor version. ISC ships odd minors (3.1, 3.3) as
[development releases][isc-versions] that are EOL as soon as the next stable
lands, so a 3.3 is not supported even while it is newer than 3.2.

[isc-versions]: https://kb.isc.org/docs/aa-00896

## Quick start

Released images are on Docker Hub as
[`dimidur/kea-prom-exporter`](https://hub.docker.com/r/dimidur/kea-prom-exporter),
for `linux/amd64` and `linux/arm64`. Each stable release is tagged with its
version (`0.5.0`). Its minor line's tag (`0.5`) points at the highest stable
release of that line, and `latest` at the highest overall, so a patch to an
older line leaves `latest` alone. A prerelease (`1.2.0-rc1`) gets only its
own tag. Pin a version. Releases after 0.3.0 have
[release notes](https://github.com/dimidur/kea-prom-exporter/releases) saying
what each one changed.

The image runs as **uid 65532** (`nonroot`), so a mounted password file must be
readable by that user; a `0600` file owned by your account is not.

```bash
VERSION=0.5.0                  # the release to run
chmod 0644 kea-password        # or: chown 65532 kea-password
docker run --rm -p 9547:9547 \
  -e KEA_URL=http://host.docker.internal:8001/ \
  -e KEA_USER=kea-ops \
  -e KEA_PASSWORD_FILE=/run/secrets/kea-password \
  -v ./kea-password:/run/secrets/kea-password:ro \
  "dimidur/kea-prom-exporter:$VERSION"
```

## Documentation

How-to:

- [Running the exporter](docs/how-to/run.md): building and running from
  source, exporting leases, subnet identity and per-pool statistics,
  shutdown, Kubernetes, your own image.
- [Scraping it](docs/how-to/scrape.md): Prometheus and Grafana Alloy.
- [Querying the metrics](docs/how-to/query.md): PromQL that does not
  double-count, configured subnets only, naming subnets by prefix, how full
  each pool is, allocation failures by subnet, alerts on a server's health,
  HA state and restarts, and finding leases.

Reference:

- [Metrics](docs/reference/metrics.md): every metric, its type, labels and
  meaning.
- [Configuration](docs/reference/configuration.md): every flag and
  environment variable.

Explanation:

- [Why the metrics are shaped this way](docs/explanation/metrics.md).
- [How the project is run](docs/explanation/project.md): compatibility check,
  coverage, badges, releases, commits.

Working on it: [CONTRIBUTING.md](CONTRIBUTING.md). Security:
[SECURITY.md](SECURITY.md).

## Roadmap

Grouped by milestone rather than date.

### v0.1: green CI, scrapes a live Kea peer

- [x] Commit `go.sum` so CI's `git diff --exit-code go.mod go.sum` step succeeds.
- [x] Verify against a live Kea peer: confirmed on 3.2.0 in hot-standby HA;
  every declared metric returns real data.
- [x] Unit tests over captured `statistic-get-all` + `status-get` fixtures, so
  regressions surface in CI without a live Kea.
- [x] Tagged `v0.1.0` with a multi-arch image published from CI.

### v0.5: every statistic, HA detail and Kea health

- [x] Full `statistic-get-all` coverage: every statistic each supported Kea
  reports is exported or deliberately not exported, the lease counters both
  server-wide and per subnet.
- [x] HA partner-side state (`remote.last-state`, `remote.role`) as a labelled
  metric, and every relationship exported rather than only the first.
- [x] HA served scopes (`local.scopes`, `remote.last-scopes`), which say which
  peer is actually answering during a failover.
- [x] Kea health from `status-get`, which every scrape already fetches: uptime
  and the time since the last configuration change, the state of Kea's
  listening sockets, whether DHCP service is disabled and by what, the HA
  partner's clock skew and unacked and connecting clients, and the packet
  queue and thread pool.

### v0.6: leases, subnets, DHCPv6 and several peers

- [x] Each lease in use as a series of its own (`--lease-export`), read from
  Kea a page at a time over a refresh interval, with an `active` mode in
  which each HA peer exports only the leases it serves.
- [x] Allocation failures per subnet, at 0 for each configured subnet until
  Kea counts one (`--allocation-failure-zeros`), so a healthy server has the
  series an alert needs.
- [x] Per-pool subnet metrics (`subnet[N].pool[P].*`), the Kea 3.x dimension,
  with `--pool-statistics`, in `_by_pool` families of their own, since the
  per-subnet metrics already count every pool. A subnet's per-pool capacity
  and assigned gauges are left out while its pools' capacities do not add up
  to its own: from a `subnet4-add` or `network4-add` until a full
  reconfiguration or a `subnet_cmds` update or deletion.
- [x] Subnet identity (`--subnet-info`): a `kea_dhcp4_subnet_info` metric
  giving each subnet ID its prefix, shared network and chosen `user-context`
  keys, read from Kea's `subnet_cmds` hook, or from `config-get` when the
  configuration hash changes.
- [ ] DHCPv6 support, mirroring the dhcp4 collector.
- [ ] Multi-target scraping: one process, several Kea peers, selected by
  `?target=<peer>` (the blackbox-exporter pattern).

### Later

- [ ] Example Prometheus alert rules and a Grafana dashboard in the repo,
  built on the exported metrics, so a new user starts with working alerts.
- [ ] A note for large servers: Kea keeps 20 samples of every statistic by
  default and `statistic-get-all` returns them all, while the exporter reads
  only the newest, so lowering the count with
  `statistic-sample-count-set-all` shrinks every scrape.
- [x] Support a long-term Kea line alongside the latest stable one, each
  checked against a real Kea in CI, so a site that does not follow every
  stable release is supported too; which line, and for how long, is set by
  [ISC's support policy][isc-versions].
- [ ] Lease changes pushed by Kea, opt-in: the exporter as an HA backup peer,
  so the lease series follow allocations and releases within about a second
  instead of a refresh interval, with the paged read still catching
  reclaimed leases.
- [ ] Kea's performance monitoring (the `perfmon` hook) for sites that load it
  with `enable-monitoring` on: how long each stage of answering a query
  takes. The series multiply per subnet, message pair and event pair, and
  Kea's statistics carry only the mean, while `perfmon-get-all-durations`
  also returns the minimum, maximum and count; both shape the design.

### Contributions welcome

- [ ] TLS to the Kea control socket (Kea 3.x supports `socket-type: https`
  with mutual TLS).
- [ ] Schema-driven metric mapping, so new Kea statistics don't need a
  recompile.
- [ ] Kea-version detection at startup, warning when the target reports a major
  version this hasn't been validated against.
- [ ] Statistics of the DHCP-DDNS daemon (`kea-dhcp-ddns`), so failed DNS
  updates are visible.

## Non-goals

- **Stork-server compatibility.** This speaks Prometheus only, with no gRPC
  stream to a Stork server. If you want Stork, run Stork.
- **isc-dhcp support.** Kea 3.x only; the legacy `isc-dhcpd` is a different
  daemon with a different management surface.
- **General-purpose Kea CLI.** Read-only: it sends only commands that read
  state. No `config-set`, no `lease-add`.

## Alternatives

- [mweinelt/kea-exporter](https://github.com/mweinelt/kea-exporter): the
  established Python exporter for Kea. As of v0.7.0 its parser predates the
  Kea 3.x per-pool statistic dimension.
- [ISC Stork](https://gitlab.isc.org/isc-projects/stork): the vendor's own
  monitoring stack. Its agent can expose Prometheus metrics, though HA state is
  surfaced through Stork's own channel rather than in that metric set.

## Support

If this is useful to you, you can sponsor the work:

[![Sponsor](https://img.shields.io/badge/Sponsor-%E2%9D%A4-db61a2?logo=github-sponsors&logoColor=white)](https://github.com/sponsors/dimidur)

## License

[MIT](LICENSE)
