# Metrics

Every metric the exporter exports, with its labels and what it means. How to
query them without double-counting is in
[Querying the metrics](../how-to/query.md); why they are shaped this way, in
[the metrics explanation](../explanation/metrics.md).

## Metric table

| metric | labels | meaning |
| --- | --- | --- |
| `kea_dhcp4_addresses_assigned` | `subnet` | leases currently issued; configured subnets only |
| `kea_dhcp4_addresses_capacity` | `subnet` | pool size |
| `kea_dhcp4_addresses_declined` | `subnet` | addresses currently declined |
| `kea_dhcp4_packets_received_total` | `type` | DHCPv4 packets in, by op |
| `kea_dhcp4_packets_sent_total` | `type` | DHCPv4 packets out, by op |
| `kea_dhcp4_packets_dropped_total` | *(none)* | inbound packets dropped, **total** |
| `kea_dhcp4_packets_dropped_by_reason_total` | `reason` | the same drops, by reason; see [Querying the metrics](../how-to/query.md) |
| `kea_dhcp4_allocation_failures_by_scope_total` | `scope` | server-wide allocation failures, partitioned by lookup scope |
| `kea_dhcp4_allocation_failures_by_cause_total` | `cause` | the **same** failures, partitioned by cause |
| `kea_dhcp4_assignments_total` | *(none)* | addresses assigned since Kea started or the statistic was reset: new leases and expired ones taken up again, not renewals; **total** |
| `kea_dhcp4_assignments_by_subnet_total` | `subnet` | the same assignments, by subnet; reset by a configuration change |
| `kea_dhcp4_leases_reclaimed_total` | *(none)* | expired leases reclaimed since Kea started or the statistic was reset; **total** |
| `kea_dhcp4_leases_reclaimed_by_subnet_total` | `subnet` | the same reclaimed leases, by subnet; reset by a configuration change |
| `kea_dhcp4_declined_reclaimed_total` | *(none)* | declined addresses returned to the pool after probation, each also counted in `kea_dhcp4_leases_reclaimed_total`; **total** |
| `kea_dhcp4_declined_reclaimed_by_subnet_total` | `subnet` | the same returned addresses, by subnet; reset by a configuration change |
| `kea_dhcp4_lease_reuses_total` | `subnet` | requests and offers answered from the client's existing lease without writing it (lease caching) |
| `kea_dhcp4_reservation_conflicts_total` | `subnet` | times a client's reserved address was held by another client's lease, by the subnet of that lease |
| `kea_dhcp4_sockets_state` | `state` | state of the DHCP sockets, all of them together, `ready`, `retrying` or `failed`: 1 for the current one, 0 for the others; a state Kea adds later is one more series; **absent when Kea leaves it out** |
| `kea_dhcp4_sockets_errors` | *(none)* | errors Kea reports across the DHCP sockets; 0 when they are ready; **absent when Kea leaves the sockets out** |
| `kea_dhcp4_service_enabled` | *(none)* | 1 when the DHCP service is enabled, 0 when Kea holds it disabled; **absent when Kea leaves it out** |
| `kea_dhcp4_service_disabled_by` | `reason` | 1 for each reason holding the service disabled, else 0: `user`, `local-command`, `remote-command`, `db-connection`; **absent when Kea leaves it out** |
| `kea_dhcp4_start_time_seconds` | *(none)* | when the daemon started, as a Unix timestamp; **absent until Kea knows it** |
| `kea_dhcp4_config_load_time_seconds` | *(none)* | when the daemon last committed a configuration, as a Unix timestamp; **absent until Kea knows it** |
| `kea_dhcp4_multi_threading_enabled` | *(none)* | 1 when the daemon runs multi-threaded, else 0; **absent when Kea leaves it out** |
| `kea_dhcp4_thread_pool_size` | *(none)* | threads in the packet-processing pool; **absent when single-threaded** |
| `kea_dhcp4_packet_queue_capacity` | *(none)* | packets the queue holds before it drops the oldest, `0` meaning unlimited; **absent when single-threaded** |
| `kea_dhcp4_packet_queue_length_average` | `window` | a decaying average of the queue's length over roughly the last `10`, `100` or `1000` packets; **absent when single-threaded** |
| `kea_dhcp4_ha_enabled` | *(none)* | 1 when Kea reports an HA relationship, 0 when the hook is not loaded |
| `kea_dhcp4_ha_local_state_info` | `relationship`, `peer`, `state`, `role`, `mode` | HA state of this peer |
| `kea_dhcp4_ha_partner_state_info` | `relationship`, `peer`, `state`, `role` | HA state of the partner; **absent until in touch** |
| `kea_dhcp4_ha_partner_in_touch` | `relationship`, `peer` | 1 once Kea has a state for the partner, including `unavailable` |
| `kea_dhcp4_ha_partner_last_contact_seconds` | `relationship`, `peer` | seconds since the last successful heartbeat to the partner; **absent until in touch** |
| `kea_dhcp4_ha_communication_interrupted` | `relationship`, `peer` | 1 when HA communication is broken |
| `kea_up` | *(none)* | 1 only when **every** control command succeeded |
| `kea_command_up` | `command` | 1 when that specific command succeeded |
| `kea_scrape_errors_total` | `command` | cumulative failures, per command |
| `kea_scrape_duration_seconds` | *(none)* | time spent collecting from Kea, emitted even when the scrape failed |
| `kea_exporter_unhandled_statistics` | *(none)* | count of Kea statistics with no mapping here, or whose value is not a number |
| `kea_exporter_unhandled_status_fields` | *(none)* | count of `status-get` fields, or states in them, this exporter cannot read: a state it does not know, or a value of the wrong type or shape |
| `kea_exporter_build_info` | `version`, `revision`, `goversion` | build identity (value always 1) |

## HA

Every HA metric except `kea_dhcp4_ha_enabled` carries the labels
`relationship` and `peer`, and a daemon with several relationships emits one
series per relationship. `kea_dhcp4_ha_enabled` stays unlabelled: it describes
the daemon, not a relationship.

`kea_dhcp4_ha_partner_last_contact_seconds` and
`kea_dhcp4_ha_partner_state_info` are deliberately **absent** until Kea has a
state for the partner, rather than 0 and an empty state. Pair them with
`kea_dhcp4_ha_partner_in_touch`, which is 1 from then on, until Kea's HA
service restarts.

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
