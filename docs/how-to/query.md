# Querying the metrics

How to read the exporter's metrics in PromQL: counting without
double-counting, keeping to configured subnets, naming subnets by prefix, how
full each pool is, allocation failures by subnet, alerting on whether a
server is serving, its HA state and when it restarted, and finding leases.
What each metric is, is in the [metric reference](../reference/metrics.md).

## Counting events without double-counting them

Kea records one event in several statistics at once, so some of the metrics
deliberately do **not** share a label. Reading them as if they did doubles the
numbers.

What follows are the rules for whoever reads these metrics. Why the exporter is
built to them is in [the metrics explanation](../explanation/metrics.md).

**Allocation failures.** Kea counts a single failure twice: once by scope
(`shared-network` or `subnet`) and once by cause (`no-pools` or
`attempts-exhausted`). Scope and cause are two *different* partitions of the
same events, and each sums to the real total on its own:

```promql
# Either of these is the real failure rate. Adding them together is not.
sum(rate(kea_dhcp4_allocation_failures_by_scope_total[5m]))
sum(rate(kea_dhcp4_allocation_failures_by_cause_total[5m]))

# Why did allocation fail?
sum by (cause) (rate(kea_dhcp4_allocation_failures_by_cause_total[5m]))
```

The `_by_subnet_and_scope` and `_by_subnet_and_cause` metrics are the same
failures again, by subnet: use them or the server-wide ones, never both
([by subnet](#allocation-failures-by-subnet)).

`attempts-exhausted` is this exporter's label for Kea's `v4-allocation-fail`.
Despite what Kea's ARM says, that statistic is not the total: it is a peer of
`no-pools`, counting failures after at least one allocation attempt.

Some Kea statistics are deliberately **not** exported: which ones, and why,
is in the metrics explanation, under
[allocation failures](../explanation/metrics.md#allocation-failures-are-two-metrics)
and [totals](../explanation/metrics.md#totals-of-other-series-are-not-exported).

**Dropped packets.** The reasons sum to the total:

```promql
sum(kea_dhcp4_packets_dropped_by_reason_total) == kea_dhcp4_packets_dropped_total
```

Use one or the other, never their sum, and alert on the total.

**Declined addresses.** `kea_dhcp4_addresses_declined` is a subset of
`kea_dhcp4_addresses_assigned`, not a sibling of it: Kea keeps declined leases
counted as assigned. So `assigned / capacity` includes them already, and
`assigned + declined` counts them twice. How far that ratio says how full the
pools are is [below](#how-full-each-pool-is).

**Lease counters.** Each `_by_subnet_total` metric breaks down the total beside
it, counting since the last configuration change: use one or the other, never
their sum. Any configuration change (`config-reload`, `config-set`, an update
from the configuration backend, or a `subnet_cmds` update or deletion) resets
the per-subnet series to 0 while the total keeps counting, so the two stop
agreeing and across a change the total is the accurate rate. Declined
addresses returned to the pool are also counted as reclaimed leases, so
`kea_dhcp4_declined_reclaimed_total` is part of
`kea_dhcp4_leases_reclaimed_total`, not an addition to it:

```promql
# Expired leases reclaimed per second, the whole server.
sum(rate(kea_dhcp4_leases_reclaimed_total[5m]))

# Which subnets they came from.
sum by (subnet) (rate(kea_dhcp4_leases_reclaimed_by_subnet_total[5m]))
```

**Per-pool metrics.** Each `_by_pool` metric counts addresses or leases its
per-subnet metric counts already: use one or the other, never their sum.

## Configured subnets only

The exporter leaves out the assigned gauge of a subnet removed from Kea's
configuration, but its other series can stay, for reasons in
[the metrics explanation](../explanation/metrics.md#a-removed-subnets-assigned-gauge-is-left-out).
To see only the subnets Kea is configured with, join on
`kea_dhcp4_addresses_capacity`, which Kea reports only for configured
subnets:

```promql
kea_dhcp4_lease_reuses_total and on (instance, subnet) kea_dhcp4_addresses_capacity
```

With the subnet identity export on, `kea_dhcp4_subnet_info` lists the
configured subnets too, but it lags Kea by about its refresh interval, and
longer after a failed read, so the join on capacity follows a removed subnet
sooner.

## Naming subnets by prefix

Every per-subnet series is labelled with the subnet's ID only. With the
subnet identity export on
([how](run.md#export-subnet-identity)), join in its prefix, shared network
or any exported user-context label from `kea_dhcp4_subnet_info`:

```promql
# Addresses in use per subnet, named by prefix and shared network.
kea_dhcp4_addresses_assigned
  * on (instance, subnet) group_left (prefix, shared_network)
    kea_dhcp4_subnet_info

# Addresses in use per site and server, from a user-context key exported as
# context_site.
sum by (instance, context_site) (
  kea_dhcp4_addresses_assigned
    * on (instance, subnet) group_left (context_site)
      kea_dhcp4_subnet_info
)
```

Keep the `instance` in such a sum. Each peer of an HA pair applies the
leases its partner sends it to its own statistics, so both peers count every
address in use, and a sum over both counts each twice.

A subnet not yet in the cached identity drops out of such a join until the
next refresh reads it.

## How full each pool is

With the per-pool export on, and a pool-id given to each pool
([how](run.md#export-per-pool-statistics)), divide a pool's assigned
addresses by its capacity. The `pool` label is the pool-id:

```promql
# Share of each pool's addresses in use, declined ones included.
kea_dhcp4_addresses_assigned_by_pool / kea_dhcp4_addresses_capacity_by_pool

# Pools more than 90 % full.
kea_dhcp4_addresses_assigned_by_pool / kea_dhcp4_addresses_capacity_by_pool > 0.9

# The same share, with the subnet's prefix, with the identity export on.
(kea_dhcp4_addresses_assigned_by_pool / kea_dhcp4_addresses_capacity_by_pool)
  * on (instance, subnet) group_left (prefix)
    kea_dhcp4_subnet_info
```

A pool can read one address too few with Kea's memfile lease database, and
lower still just after it is given a pool-id
([why](../explanation/metrics.md#leases-move-to-a-new-pool-id-late)), so set
the threshold of a small pool with that in mind: a full pool of 10 can read
0.9, which the second query does not match.

The exporter leaves both gauges out for a subnet whose pools' capacities do
not add up to its own, as after a `subnet4-add`
([why](../explanation/metrics.md#per-pool-gauges-kea-counts-again)), so an
alert on the queries above is silent for that subnet. This lists such subnets,
and every subnet of a server whose exporter has the per-pool export off:

```promql
kea_dhcp4_addresses_capacity > 0
  unless on (instance, subnet) kea_dhcp4_addresses_capacity_by_pool
```

For an alert that keeps working meanwhile, use the per-subnet
`kea_dhcp4_addresses_assigned / kea_dhcp4_addresses_capacity`. It says how
full the pools are only where every lease lies in one: Kea counts a lease
outside every pool, such as that of an address reserved outside them, as
assigned in the subnet, but the capacity is the pools' alone. With such leases
the ratio reads high, and can exceed 1.

## Allocation failures by subnet

By default (`--allocation-failure-zeros`, in the
[configuration reference](../reference/configuration.md)) each configured
subnet has a series for each scope and cause, at 0 until Kea counts a
failure under it, so an alert on a subnet fires on a change and not on a
series appearing. Each partition counts every failure once, so sum one of
them. Each HA peer counts only the failures of the allocations it makes, so
unlike the addresses in use, a sum over both peers counts a failure once:

```promql
# Subnets that failed to hand out an address in the last 15 minutes.
sum by (instance, subnet) (
  increase(kea_dhcp4_allocation_failures_by_subnet_and_cause_total[15m])
) > 0
```

A failure in a shared network counts against one of its subnets, and which
one can change from one failure to the next
([why](../explanation/metrics.md#per-subnet-allocation-failures-start-at-0)),
so sum a network's failures over its subnets, named by joining in
`kea_dhcp4_subnet_info` ([how](run.md#export-subnet-identity)):

```promql
# Failures in each shared network in the last 15 minutes.
sum by (instance, shared_network) (
  increase(kea_dhcp4_allocation_failures_by_subnet_and_scope_total{scope="shared-network"}[15m])
    * on (instance, subnet) group_left (shared_network)
      kea_dhcp4_subnet_info{shared_network!=""}
)
```

## Whether a server is serving

A state such as the sockets' is one series per state, 1 for the current one
([why](../explanation/metrics.md#changing-states-are-statesets)), so compare
the state you want with 1 rather than matching on a label alone:

```promql
# The sockets are not ready: the server cannot answer on every interface.
kea_dhcp4_sockets_state{state="ready"} != 1

# The DHCP service is disabled, and the reasons holding it off.
kea_dhcp4_service_enabled == 0
kea_dhcp4_service_disabled_by == 1
```

A server whose service is off during an HA sync is working as intended, so
alert on how long it stays off rather than on its being off:

```promql
max_over_time(kea_dhcp4_service_enabled[10m]) == 0
```

An HA peer's state reads the same way, and its role is joined in from the
relationship's info metric:

```promql
# This peer has taken over from its partner.
kea_dhcp4_ha_local_state{state="partner-down"} == 1

# The same, with this peer's role.
(kea_dhcp4_ha_local_state{state="partner-down"} == 1)
  * on (job, instance, relationship, peer) group_left (role)
    kea_dhcp4_ha_relationship_info

# The partner, as this peer last recorded it, is unavailable.
kea_dhcp4_ha_partner_state{state="unavailable"} == 1
```

Each scope of a relationship should be served by exactly one peer. With both
peers' exporters scraped, each peer's own series, `server="local"`, count who
serves each scope:

```promql
# A scope served by both peers: a split brain.
sum by (relationship, scope) (kea_dhcp4_ha_scope_served{server="local"}) > 1

# A scope served by no peer.
sum by (relationship, scope) (kea_dhcp4_ha_scope_served{server="local"}) == 0
```

The two exporters are scraped at different moments, so while a scope moves
from one peer to the other, at a failover or on its way back, one scrape can
catch the old server still serving it and the other the new one already
serving it. Give the first alert a `for:` of at least two scrape intervals,
so that a handover does not read as a split brain.

A scope also goes unserved in normal operation: while a pair starts and
syncs its leases, and after a peer fails, until the survivor takes the scope
over. At Kea's defaults a takeover needs more than a minute without a
heartbeat and, for any peer but a hot-standby primary, also more than 10
clients left unanswered; a sync lasts as long as the lease database needs, as
for the service alert above. Give the second alert a `for:` longer than both,
such as the `10m` used there, so that it fires when a takeover or a sync does
not finish.

Both queries count on both peers' exporters reporting scopes. While a pair is
upgraded one peer at a time, a peer still on exporter 0.4.x or earlier reports
none. For each scope that peer serves, the other peer's 0 is then the whole
sum, so the second alert fires for a scope that is served; the first cannot
fire until both peers report. Upgrade both exporters before relying on either.

Kea logs a warning once the partners' clocks drift more than 30 seconds
apart and terminates HA at more than 60. Alert at half the warning threshold,
before Kea logs anything, on the skew's size whichever clock is ahead:

```promql
abs(kea_dhcp4_ha_partner_clock_skew_seconds) > 15
```

The skew is absent while the partner is unavailable
([why](../explanation/metrics.md#partner-metrics-before-kea-has-a-partner-state)),
so this alert stays silent during a failover, by design.

These series come from `status-get`, so a scrape that cannot read it leaves
them absent and each query above silent; when only the HA list cannot be read,
only the HA series are absent. Alert on `kea_up == 0` beside them.

## When a server restarted

The start and load times are timestamps, so ask how long ago they were:

```promql
# Restarted in the last five minutes.
time() - kea_dhcp4_start_time_seconds < 300

# Loaded a new configuration in the last five minutes.
time() - kea_dhcp4_config_load_time_seconds < 300
```

Do not count `changes()` of them
([why](../explanation/metrics.md#times-are-timestamps)).

## Finding leases

With the lease export on ([how](run.md#export-leases)) each lease in use is
one `kea_dhcp4_lease_expiry_time_seconds` series, its value when it expires:

```promql
# Where a client is, by its MAC address.
kea_dhcp4_lease_expiry_time_seconds{mac="02:00:00:00:00:10"}

# Leases that expire within the next hour, not those already past expiry
# that Kea has yet to reclaim.
(kea_dhcp4_lease_expiry_time_seconds - time()) > 0 < 3600

# Leases in use, by subnet.
count by (subnet) (kea_dhcp4_lease_expiry_time_seconds)
```

With `--lease-export=active` on both peers of an HA pair, each lease is
exported by the peer that serves it, and the queries above usually count it
once, but at times twice or not at all: for example around a handover, in
a scrape whose `status-get` fails, while both peers serve the same scope, or
in hub-and-spoke ([when](../explanation/metrics.md#which-peer-exports-leases)).
Both peers hold every lease, so with `all` on both each lease is exported
twice, once by each peer's exporter. Drop the `instance` before counting:

```promql
count by (subnet) (
  max by (ip, mac, client_id, hostname, subnet) (kea_dhcp4_lease_expiry_time_seconds)
)
```

The leases are read over `--lease-refresh-interval`, so a lease Kea added or
dropped shows up to about that late. Alert when the reading stops:

```promql
# No whole read of the lease table for twice a 5m refresh interval.
time() - kea_exporter_lease_table_read_time_seconds > 600

# No whole read at all yet, on an exporter run with the lease export on.
absent(kea_exporter_lease_table_read_time_seconds)
```
