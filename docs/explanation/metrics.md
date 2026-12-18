# Why the metrics are shaped this way

Why the exporter's metrics are built the way they are. Each section states a
decision and the fact about Kea's output behind it. What each metric is, is in
the [metric reference](../reference/metrics.md); how to query them, in
[Querying the metrics](../how-to/query.md); how Kea produces its output is out
of scope.

## Allocation failures are two metrics

Kea counts each failed dynamic address allocation twice: once by where the
client was looked up, and once by why it failed. Each count sums to the same
number of failures, so they are two metrics, by scope and by cause. One metric
carrying both as labels would double every `sum()`.

`v4-allocation-fail-classes` is not exported: Kea puts every packet in at least
one class, so it counts the same failures as the by-cause metric.

The server-wide failure statistics are exported, not the per-subnet ones. Kea
reports the server-wide ones from startup and the per-subnet ones only after a
first failure (the live capture
`internal/kea/keatest/testdata/statistic-get-all.json` has the server-wide ones
and none of the per-subnet ones), so a healthy server would otherwise have no
series at all, and an alert could not tell "no failures" from "exporter
broken". The cost is the subnet dimension.

## Drop reasons and the drop total

The drop reasons sum to the drop total in every capture in
`internal/kea/keatest/testdata/`. Both are exported, as two metrics rather than
the total plus a label: the reasons say why packets were dropped, and the total
stays complete when a Kea release adds a reason the exporter does not know.

Between packets received and the per-type counters, the only relation assumed
is that the per-type counters never exceed packets received. A packet can be
counted as received and dropped without being counted by type: in the live
capture `internal/kea/keatest/testdata/statistic-get-all-standby.json`, from a
hot-standby standby, all 98,836 packets received were dropped as not-for-us and
every per-type counter is 0.

## Totals of other series are not exported

A statistic that counts what exported series already count would double any
`sum()`, so it is not exported:

- `pkt4-received` and `pkt4-sent`, grand totals rather than packet types;
- the server-wide `assigned-addresses` and `declined-addresses`, the totals of
  the per-subnet ones;
- the server-wide `v4-lease-reuses` and `v4-reservation-conflicts`, the sums of
  the per-subnet ones; Kea keeps the per-subnet ones across a configuration
  change, unlike the per-subnet counters below;
- the per-pool statistics (`subnet[N].pool[M].<name>`): the address gauges are
  exported per subnet, and the per-pool ones count only the addresses inside a
  pool. No per-pool key is exported, including ones the exporter does not
  otherwise know.

## Counters Kea resets on reconfiguration

Kea keeps `cumulative-assigned-addresses`, `reclaimed-leases` and
`reclaimed-declined-addresses` both server-wide and per subnet, and treats the
two levels differently. Any configuration change (`config-reload`,
`config-set`, an update from the configuration backend, or a `subnet_cmds`
update or deletion) recreates the per-subnet copies at 0, while the
server-wide copies keep counting until Kea restarts or the statistic is reset.
The captured fixtures show it: both peers had reloaded since they started, and
their per-subnet counts trail the server-wide ones.

So both levels are exported, under different names, rather than either alone:

- **The per-subnet series alone would lose counts.** Prometheus sees a reset
  only when a sample is lower than the one before it. A counter that climbs
  back past its last scraped value within one scrape interval hides its
  reset, and `rate()` misses everything counted up to that value. Every
  configuration change also puts a reset into every per-subnet series.
- **The server-wide series alone cannot say which subnet.**

The per-subnet metrics are named `_by_subnet_total` beside their total, the
way the drop reasons are named beside the drop total, so the two are never
mistaken for one family to sum.

## A removed subnet's assigned gauge is left out

Kea keeps some statistics for a subnet removed from its configuration. The
exporter leaves out the one that goes wrong on every configuration change and
reports the rest as Kea does.

- **`kea_dhcp4_addresses_assigned` is left out for a subnet Kea reports no
  capacity for.** While leases of a removed subnet remain, each
  configuration change recounts them and adds them to the assigned value
  already there, so the value would grow with every change until Kea
  restarts. Kea reports `total-addresses` only for configured subnets, so its
  absence marks a removed one. Removing a subnet's `total-addresses` with
  `statistic-remove` hides that subnet's assigned gauge too, until the next
  configuration change.
- `kea_dhcp4_addresses_declined` follows the removed subnet's declined
  leases as they are reclaimed or deleted, as it does for a configured
  subnet. If the change that removes the subnet leaves no IPv4 subnet at
  all, Kea deletes this gauge without recounting it, and a later reclaim of
  a declined lease recreates it below 0.
- `kea_dhcp4_lease_reuses_total` and `kea_dhcp4_reservation_conflicts_total`
  stay at their last values until Kea restarts, for every removed subnet.
- The reclaimed-lease counters count real reclaims of the removed subnet's
  leases as they expire.

To leave out the removed subnets' remaining series too, join on
`kea_dhcp4_addresses_capacity`:
[Querying the metrics](../how-to/query.md#configured-subnets-only).

## Statistics the exporter cannot export

A statistic the exporter has no mapping for is counted, not exported; per-pool
keys are the exception, not exported as above and not counted. A mapped
statistic whose value is not a number is counted the same way, since it means
Kea changed what the statistic holds.

A mapped statistic with no value, an empty sample list or a null, is left out of
that scrape and not counted: its mapping is complete. Kea itself does not send
either: a statistic with no samples makes Kea fail the whole
`statistic-get-all` command instead, which shows as `kea_up 0`.

## Status fields the exporter cannot read

`status-get` is read field by field. A health field whose value has the wrong
type or shape is left out of that scrape and counted in
`kea_exporter_unhandled_status_fields`, as is a state the exporter does not
know; the rest of the reply is still read, so a field a later Kea changes costs
only the metrics it feeds, never `kea_up`. A field Kea leaves out, or sends as
null, is left out and not counted: that is how Kea reports a value it does not
have. The sockets' error list is the one field whose absence is a value: Kea
lists errors only when the sockets are not ready, so no list, or a null one, is
0 errors. The HA list is the exception the other way: one that does not decode
fails the command and sends no HA metric, since an HA metric read from half a
list would misreport a pair. The daemon's health fields beside it are still
sent: the list is decoded apart from them, so a change in its shape costs only
the HA metrics, and an upgrade that reshapes the HA report is when the
daemon's own health is most worth seeing. Inside the list, the fields a later
Kea might reshape without changing the list are read one by one like the
health fields, so a value of the wrong type costs only its own series and is
counted.

The count has its own family rather than joining
`kea_exporter_unhandled_statistics`, whose name and baseline are about
statistic keys.

## Changing states are StateSets

A state that changes at runtime, such as the state Kea reports for all of the
daemon's sockets together or an HA peer's state, is a StateSet: one series per
known state, all present on every scrape, 1 for the current state and 0 for
the others. A change is then a series turning to 1, which an alert and a graph
both see, rather than a series appearing, which a query over a range can miss.
An info metric with the state as a label would start a new series on every
change.

A state Kea adds later is one more series at 1, beside the known ones at 0, and
is counted as an unhandled status field, so it shows up instead of vanishing.
An empty state sends no series at all, since all zeroes would claim it is in
none of the known states. Kea reports one when it cannot name a state, and for
the HA partner until it has a state for it
([below](#partner-metrics-before-kea-has-a-partner-state)).

## Socket and service health

Socket errors are counted, not labelled: their text is free-form and
unbounded, and stays in Kea's log. Kea collects them from every interface into
one list for all of the daemon's sockets, which is why both socket families
are named for the sockets together.

`kea_dhcp4_service_enabled` follows Kea's own `globally-disabled`, so a disable
the exporter has no reason for still shows; the reasons are separate gauges,
since several can hold at once.

## Times are timestamps

Kea reports how many seconds ago the daemon started and last committed a
configuration. Exported as they are, both would change on every scrape. The
exporter subtracts them from its own scrape time instead, so
`kea_dhcp4_start_time_seconds` and `kea_dhcp4_config_load_time_seconds` change
only on a restart or a reload, which is the event a reader wants to see.

Kea counts whole seconds by its own clock, and the exporter subtracts them from
its own, so a timestamp can move by up to a second between scrapes without
anything having happened. The exporter keeps no state to smooth that: a query
reads the age of a timestamp rather than whether it changed, since `changes()`
would count each such move as a restart
([Querying the metrics](../how-to/query.md#when-a-server-restarted)).

## The packet queue average

`kea_dhcp4_packet_queue_length_average` passes Kea's `packet-queue-statistics`
through unchanged, without subtracting the item a worker is taking. Kea's
thread pool updates the average only when a worker takes an item off the
queue, and samples the length with that item still in it, so every sample is
at least 1. A server whose queue never backs up reads just under 1, rising
towards it from 0 at the daemon's start; the average goes above 1 only when
items have queued behind one another.

The window counts items, not packets or time, although Kea's manual speaks of
packets. Besides each received packet, Kea queues work such as resuming a
packet the HA hook held for a lease update. Nothing decays while the server is
idle, and a reconfiguration keeps the value. Packets dropped while the service
is disabled never reach the queue, so the average holds still while HA waits
or syncs.

## HA relationship labels

Kea reports each HA relationship without a name, so the exporter derives both
labels from the server names it does report. `relationship` is the lower of the
two names rather than either node's own name: Kea refuses a configuration that
repeats a server name across relationships, so the lower name is unique, and
both nodes of a pair compute the same value. That is what lets the two
exporters' views of one relationship be joined. A label named after the local
server would differ between the two views, and a Prometheus label cannot be
matched against a set of names.

One exporter per Kea node is the normal deployment, and each node sees the
*other* as its peer, so `peer` alone differs between the two views of one
relationship and cannot join them:

```promql
# one relationship, two exporters: same relationship, different peer
kea_dhcp4_ha_partner_in_touch{relationship="kea-primary", peer="kea-standby"} 1  # from the primary
kea_dhcp4_ha_partner_in_touch{relationship="kea-primary", peer="kea-primary"} 1  # from the standby

max by (relationship) (kea_dhcp4_ha_communication_interrupted)  # one series per relationship
```

A relationship is consequently named after one of its two members, which from
the other member's point of view is the far server. Alerting is unaffected,
since you almost always want to know *which* node lost contact, and that is
per-`instance` anyway.

A relationship's mode and the two roles are fixed by its configuration, so they
sit on `kea_dhcp4_ha_relationship_info`, apart from the state series: as a
label there, a role changed on a reload would end every state series and start
new ones. A query that needs both joins them
([Querying the metrics](../how-to/query.md#whether-a-server-is-serving)).

`mode` is exported as Kea reports it, and Kea reports the first relationship's
mode for every relationship. That is harmless while Kea allows several
relationships only when all are hot-standby, and wrong only if Kea lifts that
restriction.

## Partner metrics before Kea has a partner state

Until Kea has a state for the partner, it reports the partner's age as 0 and its
state as an empty string. Exported as they are, those would read as "contacted
0 seconds ago" and `state=""`, so the age is withheld until the partner is in
touch and the state until it is not empty. Kea derives the age, the state and
in-touch from the same partner state, so the two gates are the same condition;
each checks the field its metric reads.

The partner's clock skew and failure-detection counts are gated with the age,
so the partner's series appear together. The clock skew stays absent beyond
that, whenever Kea reports it as null: Kea has not measured it yet, or has
cleared it because the partner is unavailable.

## Which peer counts failure detection

Kea counts only the traffic a peer does not serve itself, and only while
communication is interrupted: that is how a peer judges whether its partner
still answers its own clients. Kea's `unacked-clients-left` is
`max-unacked-clients` (10 by default) minus the clients left unanswered, plus
one, while communication is interrupted and no more than that many are
unanswered, and 0 otherwise.

A standby in hot-standby, or either peer in load-balancing, produces the
counts. A hot-standby primary normally serves all the traffic, so its counts
stay 0 and its `kea_dhcp4_ha_partner_unacked_clients_left` reads
`max-unacked-clients` plus one during an interruption; it takes over on the
interruption alone. Narrowing its scopes with the `ha-scopes` command makes it
count.

## Scopes served

Kea records the partner's scopes only from a successful heartbeat and keeps
them when an exchange with the partner fails, so from the first failure on
`last-scopes` names what the partner served before. Exported then, the
partner's series would claim it still answers while this peer may have taken
its scope over. So the partner's series are sent only while Kea's record of
the partner is current, and withheld:

- before the first heartbeat result, when there are no scopes yet;
- once Kea records the partner as `unavailable`, which a failed heartbeat or
  any other failed exchange does at once, up to a minute before communication
  counts as interrupted;
- while communication is interrupted, which also covers a peer that stopped
  its heartbeat, as `terminated` does, with the partner's state and scopes
  frozen as last heard.

Each peer's own series, `server="local"`, say who is answering throughout. Two
options were rejected: exporting the partner's series always, documented as
possibly stale, which would leave "each scope served by exactly one peer"
impossible to alert on; and exporting only each peer's own scopes, which gives
no view of a partner whose exporter is not scraped.

A scope is named after the server that owns it, and only a primary or a
secondary owns one: a standby or a backup has none, so neither by default nor
on failover does any peer serve a scope of its name. So the candidates are the
names of the primary and secondary servers, and any other name Kea reports in
either half. Each half has one series per candidate, 1 when it serves it and 0
when it does not, so a scope nobody serves is a 0 to alert on rather than a
missing series, as for [the states](#changing-states-are-statesets). A
reported name outside the owners is any configured peer's, a standby's or a
backup's included, handed to a peer with the `ha-scopes` command, or one from
a partner whose own configuration names its peers differently: a
configuration matter, not something a later Kea changed, so it is exported
like any other scope and not counted as unhandled.

## Defensive choices

The exporter parses JSON that might not have come from a healthy Kea, and
defends where a bad field would cost more than itself:

- **Duplicate HA label sets are made distinct.** A duplicate series fails the
  whole scrape with HTTP 500, losing every metric, so two relationships that
  would share labels get a suffix instead.
- **A subnet key without the `subnet[N].<name>` shape is unmapped.** Read as
  the statistic it resembles, it would export a duplicate of that statistic's
  series.
- **Label values come back from one classifier, as a slice.** A wrong number of
  label values panics, and the panic fails every scrape that reaches the
  statistic.
- **A scope listed twice is one series.** Kea writes each scope list from a
  set, so it never repeats a name; read as given, a repeated one would be a
  duplicate series.

Where a bad field costs only itself, it is documented rather than defended: an
HA state the exporter does not know adds one series, and is counted
([Changing states are StateSets](#changing-states-are-statesets)).

## Where the numbers come from

On each `/metrics` request the exporter POSTs the control command of each of
its scrapers to the `kea-dhcp4` HTTP control socket and translates the
replies.

**Every scrape runs a round of its own.** Overlapping scrapes, from two
Prometheus servers or a person with `curl`, each send Kea their own round, as
each scrape of node_exporter, mysqld_exporter and blackbox_exporter runs on
its own. Sharing a round would hand one scraper a result gathered under
another's time limit: a round cut short for a scraper with little time would
report Kea down to one that could have waited, and a round run for a scraper
with a long time would outlast the limit of one with little. The price is one
round per scraper for Kea.

**A scrape runs under Prometheus's own timeout.** Prometheus sends its scrape
timeout with each scrape, in `X-Prometheus-Scrape-Timeout-Seconds`. The scrape
is answered within that timeout less `--scrape-timeout-offset`, so before
Prometheus gives up, as mysqld_exporter and blackbox_exporter do.
`--kea-timeout` caps that limit, as blackbox_exporter's module timeout does,
and is the limit itself without the header, as from `curl`. One deadline, a
little short of the limit, bounds every command of the round, so a round that
runs out of time still reports `kea_up` 0 and the failed commands rather than
nothing, and nobody has to work out a budget per command. A scrape whose
client goes away takes its round with it, and its cancelled commands are
neither logged nor counted in `kea_scrape_errors_total`: they say nothing
about Kea, and an alert on that counter would fire for every interrupted
scrape. A command that ran out of time does count. The Kea client also gives
each command `--kea-timeout` at most, whatever deadline it is sent under, as
haproxy_exporter and elasticsearch_exporter bound theirs, so no command can
outlast the longest scrape.

**Unknown statistic keys are logged once and not exported, never fatal.**
A future Kea release that adds statistics degrades to *missing* metrics rather
than *no* metrics, and `kea_exporter_unhandled_statistics` counts them. On the
supported Kea the count is 0, so a count above 0 after a Kea upgrade means the
new release reports statistics this exporter does not know yet. A hook that
reports statistics of its own, such as `perfmon` with monitoring enabled,
raises the count without an upgrade: compare against your server's own
baseline then.
