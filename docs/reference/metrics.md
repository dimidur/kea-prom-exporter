# Metrics

Every metric the exporter exports, with its type, its labels and what it
means. How to query them without double-counting is in
[Querying the metrics](../how-to/query.md); why they are shaped this way, in
[the metrics explanation](../explanation/metrics.md).

With a [targets file](configuration.md#targets-file), each Kea's metrics are
at `/probe?target=<name>`, with the names and labels below, and
`kea_exporter_build_info` stays at `/metrics` with the metrics of the
exporter's process.

## Metric table

| metric | type | labels | meaning |
| --- | --- | --- | --- |
| `kea_dhcp4_addresses_assigned` | gauge | `subnet` | leases currently issued, declined ones and those outside every pool included; configured subnets only |
| `kea_dhcp4_addresses_capacity` | gauge | `subnet` | pool size: the addresses in the subnet's pools, and none outside them, so `kea_dhcp4_addresses_assigned` can exceed it |
| `kea_dhcp4_addresses_declined` | gauge | `subnet` | addresses currently declined |
| `kea_dhcp4_addresses_capacity_by_pool` | gauge | `subnet`, `pool` | pool size of the pools of one pool-id of a subnet; `pool` is the pool-id, `0` for every pool without one; never to be added to `kea_dhcp4_addresses_capacity`, which counts the same pools; left out for a subnet whose pools' capacities do not add up to its own, or cannot be read; only with `--pool-statistics` |
| `kea_dhcp4_addresses_assigned_by_pool` | gauge | `subnet`, `pool` | addresses Kea counts as assigned in the pools of one pool-id of a subnet; never to be added to `kea_dhcp4_addresses_assigned`, which also counts leases outside every pool; after a configuration change a lease outside every pool counts under `0`; left out for a pool-id no pool has, and for a subnet whose pools' capacities do not add up to its own, or cannot be read; only with `--pool-statistics` |
| `kea_dhcp4_addresses_declined_by_pool` | gauge | `subnet`, `pool` | addresses Kea counts as declined in the pools of one pool-id of a subnet; never to be added to `kea_dhcp4_addresses_declined`, which also counts leases outside every pool; after a configuration change a lease outside every pool counts under `0`; left out for a pool-id no pool has; only with `--pool-statistics` |
| `kea_dhcp4_packets_received_total` | counter | `type` | DHCPv4 packets in, by op |
| `kea_dhcp4_packets_sent_total` | counter | `type` | DHCPv4 packets out, by op |
| `kea_dhcp4_packets_dropped_total` | counter | *(none)* | inbound packets dropped, **total** |
| `kea_dhcp4_packets_dropped_by_reason_total` | counter | `reason` | the same drops, by reason; see [Querying the metrics](../how-to/query.md) |
| `kea_dhcp4_allocation_failures_by_scope_total` | counter | `scope` | server-wide allocation failures, partitioned by lookup scope |
| `kea_dhcp4_allocation_failures_by_cause_total` | counter | `cause` | the **same** failures, partitioned by cause |
| `kea_dhcp4_allocation_failures_by_subnet_and_scope_total` | counter | `subnet`, `scope` | the same failures as `kea_dhcp4_allocation_failures_by_scope_total`, by subnet, never to be added to it; 0 for each scope of a configured subnet Kea has counted no failure under, unless `--allocation-failure-zeros=false`; a removed subnet's as Kea reports them, until Kea restarts or the statistic is removed; a failure in a shared network counts against one of its subnets, which can change from one failure to the next |
| `kea_dhcp4_allocation_failures_by_subnet_and_cause_total` | counter | `subnet`, `cause` | the same failures as `kea_dhcp4_allocation_failures_by_cause_total`, by subnet, never to be added to it or to the by-subnet-and-scope metric; 0 for each cause of a configured subnet Kea has counted no failure under, unless `--allocation-failure-zeros=false`; a removed subnet's as Kea reports them, until Kea restarts or the statistic is removed; a failure in a shared network counts against one of its subnets, which can change from one failure to the next |
| `kea_dhcp4_assignments_total` | counter | *(none)* | addresses assigned since Kea started or the statistic was reset: new leases and expired ones taken up again, not renewals; **total** |
| `kea_dhcp4_assignments_by_subnet_total` | counter | `subnet` | the same assignments, by subnet; reset by a configuration change |
| `kea_dhcp4_assignments_by_pool_total` | counter | `subnet`, `pool` | assignments Kea counts for the pools of one pool-id of a subnet; never to be added to `kea_dhcp4_assignments_by_subnet_total`; reset by a configuration change; only with `--pool-statistics` |
| `kea_dhcp4_leases_reclaimed_total` | counter | *(none)* | expired leases reclaimed since Kea started or the statistic was reset; **total** |
| `kea_dhcp4_leases_reclaimed_by_subnet_total` | counter | `subnet` | the same reclaimed leases, by subnet; reset by a configuration change |
| `kea_dhcp4_leases_reclaimed_by_pool_total` | counter | `subnet`, `pool` | reclaimed leases Kea counts for the pools of one pool-id of a subnet; never to be added to `kea_dhcp4_leases_reclaimed_by_subnet_total`; reset by a configuration change; only with `--pool-statistics` |
| `kea_dhcp4_declined_reclaimed_total` | counter | *(none)* | declined addresses returned to the pool after probation, each also counted in `kea_dhcp4_leases_reclaimed_total`; **total** |
| `kea_dhcp4_declined_reclaimed_by_subnet_total` | counter | `subnet` | the same returned addresses, by subnet; reset by a configuration change |
| `kea_dhcp4_declined_reclaimed_by_pool_total` | counter | `subnet`, `pool` | returned declined addresses Kea counts for the pools of one pool-id of a subnet; never to be added to `kea_dhcp4_declined_reclaimed_by_subnet_total`; reset by a configuration change; only with `--pool-statistics` |
| `kea_dhcp4_lease_reuses_total` | counter | `subnet` | requests and offers answered from the client's existing lease without writing it (lease caching) |
| `kea_dhcp4_reservation_conflicts_total` | counter | `subnet` | times a client's reserved address was held by another client's lease, by the subnet of that lease |
| `kea_dhcp4_sockets_state` | gauge | `state` | state of the DHCP sockets, all of them together, `ready`, `retrying` or `failed`: 1 for the current one, 0 for the others; a state Kea adds later is one more series; **absent when Kea leaves it out** |
| `kea_dhcp4_sockets_errors` | gauge | *(none)* | errors Kea reports across the DHCP sockets; 0 when they are ready; **absent when Kea leaves the sockets out** |
| `kea_dhcp4_service_enabled` | gauge | *(none)* | 1 when the DHCP service is enabled, 0 when Kea holds it disabled; **absent when Kea leaves it out** |
| `kea_dhcp4_service_disabled_by` | gauge | `reason` | 1 for each reason holding the service disabled, else 0: `user`, `local-command`, `remote-command`, `db-connection`; **absent when Kea leaves it out** |
| `kea_dhcp4_start_time_seconds` | gauge | *(none)* | when the daemon started, as a Unix timestamp; **absent until Kea knows it** |
| `kea_dhcp4_config_load_time_seconds` | gauge | *(none)* | when the daemon last committed a configuration, as a Unix timestamp; **absent until Kea knows it** |
| `kea_dhcp4_multi_threading_enabled` | gauge | *(none)* | 1 when the daemon runs multi-threaded, else 0; **absent when Kea leaves it out** |
| `kea_dhcp4_thread_pool_size` | gauge | *(none)* | threads in the packet-processing pool; **absent when single-threaded** |
| `kea_dhcp4_packet_queue_capacity` | gauge | *(none)* | items the queue holds before it drops the oldest, `0` meaning unlimited; **absent when single-threaded** |
| `kea_dhcp4_packet_queue_length_average` | gauge | `window` | a decaying average of the queue's length, sampled each time a worker takes an item off the queue, over roughly the last `10`, `100` or `1000` items; approaching 1 from below when the queue never backs up ([why](../explanation/metrics.md#the-packet-queue-average)); **absent when single-threaded** |
| `kea_dhcp4_ha_enabled` | gauge | *(none)* | 1 when Kea reports an HA relationship, 0 when the hook is not loaded |
| `kea_dhcp4_ha_local_state` | gauge | `relationship`, `peer`, `state` | HA state of this peer: 1 for the current one, 0 for the others; a state Kea adds later is one more series; **absent when Kea reports an empty state** |
| `kea_dhcp4_ha_partner_state` | gauge | `relationship`, `peer`, `state` | HA state of the partner as this peer last recorded it, the same way; **absent until in touch** |
| `kea_dhcp4_ha_relationship_info` | gauge | `relationship`, `peer`, `mode`, `role`, `partner_role` | the relationship's mode, this peer's role and the partner's, `partner_role` empty without a partner (value always 1) |
| `kea_dhcp4_ha_partner_in_touch` | gauge | `relationship`, `peer` | 1 once Kea has a state for the partner, including `unavailable` |
| `kea_dhcp4_ha_partner_last_contact_seconds` | gauge | `relationship`, `peer` | seconds since the last successful heartbeat to the partner; **absent until in touch** |
| `kea_dhcp4_ha_communication_interrupted` | gauge | `relationship`, `peer` | 1 when HA communication is broken |
| `kea_dhcp4_ha_partner_clock_skew_seconds` | gauge | `relationship`, `peer` | the partner's clock minus this peer's, in seconds, signed; **absent until in touch, and while Kea reports it as null** |
| `kea_dhcp4_ha_partner_unacked_clients` | gauge | `relationship`, `peer` | clients this peer has seen the partner leave unanswered while communication is interrupted, among the traffic this peer does not serve; **absent until in touch** |
| `kea_dhcp4_ha_partner_unacked_clients_left` | gauge | `relationship`, `peer` | while communication is interrupted, Kea's count of how many more clients must go unanswered before its failure detection counts the partner as down, else 0; **absent until in touch** |
| `kea_dhcp4_ha_partner_connecting_clients` | gauge | `relationship`, `peer` | clients this peer has seen trying to reach the partner while communication is interrupted, among the traffic this peer does not serve; **absent until in touch** |
| `kea_dhcp4_ha_partner_analyzed_packets` | gauge | `relationship`, `peer` | packets this peer has analysed to judge whether the partner still answers, since it last heard from it, among the traffic this peer does not serve; **absent until in touch** |
| `kea_dhcp4_ha_scope_served` | gauge | `relationship`, `peer`, `server`, `scope` | 1 when the server serves the HA scope, else 0: `server` is `local` for this peer, `partner` for the partner as this peer last heard from it; one series per scope, each the name of a primary or secondary server, or any other name Kea reports; the partner's series are **absent until in touch, while Kea records it as `unavailable`, and while communication is interrupted** |
| `kea_dhcp4_lease_expiry_time_seconds` | gauge | `ip`, `mac`, `client_id`, `hostname`, `subnet` | one series per lease in use, with `--lease-export=all`, or per lease this server serves with `active`, none there in a scrape whose `status-get` fails or whose HA list cannot be read: when it expires, as a Unix timestamp, `+Inf` for a lease that never does; `client_id` empty when Kea keeps none for the lease, which it does not with `match-client-id` false, and `hostname` empty when the lease has none; read from Kea in pages over `--lease-refresh-interval`, so it lags Kea by about that; **absent with the lease export off** |
| `kea_exporter_lease_table_read_time_seconds` | gauge | *(none)* | when the exporter last finished reading Kea's whole lease table, as a Unix timestamp; **absent with the lease export off, and until the first read ends** |
| `kea_dhcp4_subnet_info` | gauge | `subnet`, `prefix`, `shared_network`, then one `context_` label per key of `--subnet-info-labels` | always 1, one series per subnet Kea is configured with: its ID, its prefix, the shared network it is in, empty outside one, and the value of each user-context key named, a string as it is, a number or `true` or `false` as Kea wrote it, empty for anything else or a key the subnet lacks; read from Kea and cached, so it lags Kea by about `--subnet-info-refresh-interval`; **absent without `--subnet-info`, and until identity is first read** |
| `kea_exporter_subnet_info_read_time_seconds` | gauge | *(none)* | when the exporter last read Kea's subnet identity, or found Kea's configuration unchanged since, as a Unix timestamp; **absent without `--subnet-info`, and until identity is first read** |
| `kea_up` | gauge | *(none)* | 1 unless a control command failed with nothing standing in for its metrics; a failed `lease4-get-page` leaves it at 1 while the leases read earlier are exported in its place, and a failed subnet command while the subnet identity read earlier is |
| `kea_command_up` | gauge | `command` | 1 when that command succeeded on its last attempt; a command not sent in a scrape, such as a lease page not yet due, keeps its last attempt's value; **absent until its first attempt** |
| `kea_scrape_errors_total` | counter | `command` | cumulative failures, per command; a command cancelled because the scrape's client went away is not counted |
| `kea_scrape_duration_seconds` | gauge | *(none)* | time spent collecting from Kea, emitted even when the scrape failed |
| `kea_exporter_unhandled_statistics` | gauge | *(none)* | count of Kea statistics with no mapping here, or whose value is not a number |
| `kea_exporter_unhandled_status_fields` | gauge | *(none)* | count of `status-get` fields, or states in them, this exporter cannot read: a state it does not know, or a value of the wrong type or shape |
| `kea_exporter_build_info` | gauge | `version`, `revision`, `goversion` | build identity (value always 1) |

## HA

Every HA metric except `kea_dhcp4_ha_enabled` carries the labels
`relationship` and `peer`, and a daemon with several relationships emits each
relationship's series under its own labels. `kea_dhcp4_ha_enabled` stays
unlabelled: it describes the daemon, not a relationship.

**Absent until in touch** means left out, rather than 0 or an empty state,
until Kea has a state for the partner
([why](../explanation/metrics.md#partner-metrics-before-kea-has-a-partner-state)).
Pair such a metric with `kea_dhcp4_ha_partner_in_touch`, which is 1 from then
on, until Kea's HA service restarts. Which peer produces the failure-detection
counts is in
[the metrics explanation](../explanation/metrics.md#which-peer-counts-failure-detection),
and why the partner's scope series are withheld longer, in
[Scopes served](../explanation/metrics.md#scopes-served).

Kea records the partner as `unavailable` after a failed exchange with it, such
as a heartbeat, and that state is exported: it is the one to alert on. A
partner never reached shows it too, with the age counted from the HA service's
start.

**`relationship` and `peer`.** Kea supports several HA relationships per daemon
(hub-and-spoke), and all of them are exported. Kea gives them no names, so both
labels are derived from the server names it does report:

- **`relationship`** is the lower of the two names, so that **both nodes of a
  pair compute the same value**. It is unique per relationship, so it alone
  tells one relationship from another.
- **`peer`** is the partner's `server-name`. It names the *other* end, so a
  sample carrying `peer=X` was observed from X's partner. On the node whose
  name sorts lower, it is the name `relationship` does not show; on the other
  node the two are equal.

Why the lower name is unique and agrees across both nodes is in
[the metrics explanation](../explanation/metrics.md#ha-relationship-labels),
with how two exporters' views of one relationship join.

On a backup server or in `passive-backup` mode the partner metrics are
**absent** rather than 0, and both labels fall back to the local server's name.
**The join property does not hold there**: each node names the relationship
after itself, so the two views do not share a `relationship` value. This
applies to every member in `passive-backup` mode, and to a backup peer inside
an otherwise ordinary hot-standby or load-balancing relationship.

**Caveat on `mode`, latent.** Every relationship reports the *first*
relationship's mode, which is harmless today
([the metrics explanation](../explanation/metrics.md#ha-relationship-labels)).

## Build identity

`--version` prints the same identity as `kea_exporter_build_info`. For a
released image both come from the build; for a local `go build` the version
reads `dev` and the revision comes from Go's VCS stamping, suffixed `-dirty`
when the working tree had uncommitted changes.
