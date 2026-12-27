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

Both levels are exported, each as the two metrics, the per-subnet ones named
`_by_subnet_and_scope` and `_by_subnet_and_cause` so the two levels are never
mistaken for one family to sum.

## Per-subnet allocation failures start at 0

Kea reports the server-wide failures from startup, but a subnet's only from
the first failure counted under each scope and cause: the live capture
`internal/kea/keatest/testdata/statistic-get-all.json` has the server-wide ones
and none of the per-subnet ones, and the compatibility check holds Kea 3.0
and 3.2 to it, though Kea's manual says every statistic is set up when Kea
starts ("Statistics Lifecycle" in the ARM). A healthy server would then have
no per-subnet series at all, and an alert could not tell "no failures" from
"exporter broken". So by default the exporter reports 0 for each scope and
cause of a configured subnet until Kea counts a failure under it. The zeros
add a series for each scope and cause of every configured subnet, so on a
server with many subnets `--allocation-failure-zeros=false` leaves them out.

The exporter reports a 0 only for a failure key Kea leaves out of its reply,
so Kea's own count always wins, and a key Kea reports with no value is left
out, as any statistic with none is. A subnet is configured when Kea reports
its capacity, `total-addresses`, as for the assigned gauge.

Unlike the counters in
[Counters Kea resets on reconfiguration](#counters-kea-resets-on-reconfiguration),
Kea keeps a subnet's failure keys across a configuration change; only a
restart, `statistic-reset` or `statistic-remove` resets them. So, short of
those, the per-subnet failures add up to the server-wide ones, and a 0 never
stands in for a count Kea once had. For their siblings, lease reuses and
reservation conflicts, Kea itself sets an absent key to 0 when it applies a
configuration; the exporter's 0 is the same rule for the failure keys,
applied at every scrape.

A failure in a shared network counts against the last of its subnets the
client tried. The client starts from the subnet selected for it, or from a
subnet of the network Kea picked an address in more recently, so which
subnet carries a failure can change from one failure to the next.
Per-subnet failures inside a shared network mean something only summed over
the network, which `kea_dhcp4_subnet_info` names
([Querying the metrics](../how-to/query.md#allocation-failures-by-subnet)).

What follows from Kea's own rules:

- After `statistic-remove-all`, or a `statistic-remove` of a subnet's
  `total-addresses`, the subnet no longer counts as configured, and its
  zeros stop until a configuration change brings its capacity back, as its
  assigned gauge does.
- A subnet ID given to a new subnet carries on the old subnet's failure
  counts, since Kea keeps them by ID.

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
- the per-pool statistics (`subnet[N].pool[P].<name>`) in the per-subnet
  families: they count by pool-id what the per-subnet ones count already, and
  have [families of their own](#per-pool-statistics-are-metrics-of-their-own).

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
- `kea_dhcp4_lease_reuses_total`, `kea_dhcp4_reservation_conflicts_total`
  and the per-subnet allocation failures stay at their last values until Kea
  restarts or the statistic is removed, for every removed subnet, which gets
  no zeros.
- The reclaimed-lease counters count real reclaims of the removed subnet's
  leases as they expire.

To leave out the removed subnets' remaining series too, join on
`kea_dhcp4_addresses_capacity`:
[Querying the metrics](../how-to/query.md#configured-subnets-only).

## Per-pool statistics are metrics of their own

Kea keeps six of its per-subnet statistics for the subnet's pools as well,
keyed by pool-id, an integer set on a pool in Kea's configuration. Pools of
one subnet with the same pool-id share its statistics, and every pool without
one has pool-id 0. So the `pool` label names a pool-id, not an address range,
and a subnet whose pools have no pool-ids has one series for all of them.

The per-subnet metrics already count every pool, so the per-pool ones are
families of their own, named `_by_pool`, rather than more series of the
per-subnet families, where every `sum()` would count each pool twice.

They are off by default, behind `--pool-statistics`. Each pool-id adds a
series to each family, they say little more than the per-subnet metrics until
pools have pool-ids, and Kea does not always count them right, as the next
sections say.

Kea's per-pool statistics do not say which addresses a pool holds, and the
exporter does not add it: one pool-id can stand for several ranges, and
reading them would cost a `subnet4-get` for each subnet, since `subnet4-list`
leaves them out.

## Leases move to a new pool-id late

Kea stores a pool-id in each lease, and on a configuration change counts the
lease under that one, not under the pool its address is in. Giving a pool a
pool-id changes no stored lease, so the pool's assigned addresses start at 0
although its leases are still in use. A renewal that Kea writes to its lease
database stores the new pool-id in the lease without counting it there, and a
release or an expiry still takes 1 off, so the value can fall below 0. The
pool's declined addresses go wrong the same way: they start at 0, and fall
below it when Kea recovers an address declined earlier. Both are right only
after a further configuration change, once every lease has been renewed or has
ended ([the steps](../how-to/run.md#export-per-pool-statistics)).

One error remains with Kea's memfile lease database. In a subnet whose leases
all hold a pool-id above 0, each configuration change counts one of them
under pool-id 0, so the lowest pool-id with leases has one address too few.

The exporter exports these values as Kea reports them: the pools' capacities
still add up to the subnet's, so the check that leaves out
[gauges Kea counts again](#per-pool-gauges-kea-counts-again) does not catch
them.

## A pool-id with no pools has no gauges

A lease given outside every pool holds pool-id 0, and so does one stored
before its pool had a pool-id. So in a subnet whose pools all have one, a
configuration change counts those leases under a pool-id no pool has; when
there are none, Kea with memfile counts one other lease there
([above](#leases-move-to-a-new-pool-id-late)). Kea never removes that
statistic: each change adds the assigned leases on top of what it held, and
sets the declined ones anew. A pool given that pool-id later starts from what
it held, until the next configuration change. Kea reports
`total-addresses` only for a pool-id some pool has, so the exporter leaves out
`kea_dhcp4_addresses_assigned_by_pool` and
`kea_dhcp4_addresses_declined_by_pool` for a pool-id without one; any counters
Kea reports for it are exported as they are.

## Per-pool gauges Kea counts again

`subnet4-add` and `network4-add`, from Kea's `subnet_cmds` hook, count every
existing pool's capacity again on top of what it held, and its assigned leases
again on top too, while the subnet's own capacity and assigned addresses stay
right; a pool's declined addresses are set anew, not counted again. The values
stay that way until a full reconfiguration, or a `subnet_cmds` update or
deletion such as `subnet4-update`, counts every pool anew. While Kea counts
them right, the capacities of a subnet's pools add up to its own, so a reply in
which they do not shows Kea's figures for the subnet's pools are not right.
For such a subnet the exporter leaves out
`kea_dhcp4_addresses_capacity_by_pool` and
`kea_dhcp4_addresses_assigned_by_pool`, logs the subnet at debug with both
capacities, and exports the rest as Kea reports them. A subnet whose own
capacity or a pool's cannot be read is treated the same way, since nothing
then shows its pools are right, and is logged without capacities.

## Statistics the exporter cannot export

A statistic the exporter has no mapping for is counted, not exported, a
per-pool one included. A mapped statistic whose value is not a number is
counted the same way, since it means Kea changed what the statistic holds.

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
counted. One of them costs more: with `--lease-export=active`, a server
whose own scope list cannot be read is taken to serve no scope in that
relationship, so it exports none of the leases that relationship would
give it ([Which peer exports leases](#which-peer-exports-leases)).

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

## Subnet identity is an info metric

Kea's statistics name a subnet by its ID only, so every per-subnet series
carries just the `subnet` label. A subnet's prefix, shared network and
user-context are configuration, not statistics. Put on every per-subnet
series, they would repeat on each one and start new series whenever they
changed. `kea_dhcp4_subnet_info` carries them once per subnet instead, always
1, to be joined in with `group_left` where a query wants them, as
node_exporter's `node_network_info` carries what names an interface. It is
off by default, since reading it costs Kea commands and log lines: without
`--subnet-info` the exporter sends no subnet command.

## How subnet identity is read

How identity is read depends on what Kea offers, which the exporter asks
with `list-commands` on each refresh, so loading or unloading the hook needs
no exporter restart:

| Kea | Each refresh |
| --- | --- |
| `subnet_cmds` hook loaded, no user-context labels | `subnet4-list` |
| `subnet_cmds` hook loaded, user-context labels | `config-hash-get`; when the hash changed, `subnet4-list`, then one `subnet4-get` per subnet |
| no `subnet_cmds` hook | `config-hash-get`; when the hash changed, `config-get` |

`subnet4-list` walks only the subnets, but has no user-context. `subnet4-get`
has a subnet's user-context and no reservations, but takes one call per
subnet. Kea logs every command it receives at INFO, and `subnet4-list` and
`subnet4-get` each log a second line, so a read of user-context logs about
two lines per subnet. `config-hash-get` spares Kea no work: Kea serialises
its whole configuration to hash it on every call, which in one run on Kea
3.2.1 with 10,000 host reservations took 53 to 61 ms against about 62 ms for
`config-get`. It spares the transfer and the exporter's decode only, so it
is sent only where it saves a `subnet4-get` per subnet or a `config-get`.
Kea's last reload time could not stand in for the hash: it is when a
configuration was last committed, and the hook changes subnets without a
commit.

## Without the subnet hook, Kea's whole configuration is read

Without the hook, identity comes from `config-get`, Kea's whole
configuration with every secret in it: hook parameters such as an HA
password, and a control socket's password. Kea hides them only in its own
logs. The exporter decodes only each subnet's ID, prefix, shared network and
user-context of the reply, and logs a warning whenever it starts reading
this way. The hook is preferred for that reason, not for speed.

## Subnet identity is cached

Identity is read in scrapes, about once per
`--subnet-info-refresh-interval`, and the scrapes between export the cached
identity, which the metric's help says, as
[Writing exporters](https://prometheus.io/docs/instrumenting/writing_exporters/#scheduling)
asks of a cached metric. A read of user-context that does not fit one scrape
goes on in the next, its `subnet4-get` calls taking turns with the lease
pages, as [the order a scrape reads in](#the-order-a-scrape-reads-in)
explains, and the cache changes only once it has ended.
`kea_exporter_subnet_info_read_time_seconds` says when identity was last
read or found unchanged.

A subnet command that fails while identity is cached leaves `kea_up` at 1,
and the cached identity is exported in its place: dropping it would show
every subnet gone from Kea's configuration when it is the subnet commands
that failed. `kea_command_up` and `kea_scrape_errors_total` report the
failure. Only with nothing read yet does a failure set `kea_up` to 0.

## User-context keys become labels

User-context is free-form JSON, so only the keys `--subnet-info-labels`
names become labels, each `context_` followed by the key. A key whose
characters a label name cannot hold is renamed, never refused, as
kube-state-metrics does with Kubernetes labels; how is in the
[configuration reference](../reference/configuration.md), and what a label
holds in the [metric reference](../reference/metrics.md). Labels come from
a subnet's own user-context, not its shared network's.

## The order a scrape reads in

A Kea answers its control commands one at a time, so the commands of one
scrape queue at Kea and their times add up, and running them at once would
not make them faster. When a scrape runs out of time it is the command
running last that is cut, so a scrape reads in order of importance, the long
reads last. `statistic-get-all` and `status-get` run first: they say whether
Kea is up and serving, and each is one command that cannot be left for
later. Subnet identity's commands run next: it labels the per-subnet series,
and its commands are few, none between refreshes, and on a refresh while
the configuration is unchanged `list-commands` and one `config-hash-get` or
`subnet4-list`. The reads that can go on in a later scrape run last, after every
command that cannot: the `subnet4-get` of each subnet, when user-context is
exported, and the lease pages.

Those two reads take turns in the time left, shared by the time their calls
take: each turn goes to the read whose calls have taken the least time in
the scrape, the subnets on a tie. So a read of 0.6 ms `subnet4-get` calls and
one of 9 ms pages get the same time while both run, and each sends its first
call before either sends a second, while the scrape has the most time left.
Each starts a call only while twice its last call's time is left before the
scrape's deadline, so a scrape reads as much as fits, a long read takes the
fewest scrapes, and nothing is decided by time but the one deadline. Nothing
is carried from one scrape to the next, so a slow page in one scrape holds
back no read in the next. Turns by count of calls were rejected: they would
give the 9 ms pages about 94% of the time. A fixed share of the scrape for
each read was rejected too: it leaves for a later scrape work that would
have fitted. So was reading the leases first: their first read is not paced,
and would fill scrapes ahead of subnet identity.

In the active lease export, `status-get` runs before the subnets as in the
others, and still picks the leases its scrape exports: it leaves its HA
list to the lease pages later in the same scrape, never to another.

## The lease table is read over an interval, not every scrape

Kea's lease table can hold tens of thousands of leases. An exporter that
lists it on every scrape makes Kea's work grow with how often Prometheus
scrapes, and how many Prometheus servers do. The lease export reads it at a
pace of its own instead: about one read of the whole table per
`--lease-refresh-interval`, and fewer when scrapes come less often.

It reads `lease4-get-page`, which every lease backend answers in address
order, each page starting after the last address of the page before, and
spreads one read of the whole table over the refresh interval. The first
read is not paced, so the leases are there from the first scrape that can
read them all; each later read goes at the rate of pages the read before
needed, so a table that has shrunk is read again sooner than the interval,
and one that has grown later. Pages are read inside scrapes, which
Prometheus asks to be synchronous
([Writing exporters](https://prometheus.io/docs/instrumenting/writing_exporters/#scheduling)),
not by a background task that polls Kea while nobody scrapes. A scrape reads
the pages that are due and fit its deadline, so a short interval cannot make
a scrape read the table more than once. A scrape that finds another reading
exports the leases read so far. The pages are read in a scrape's last
phase, in turns with any read of subnet detail, as
[the order a scrape reads in](#the-order-a-scrape-reads-in) explains.

Each page replaces the leases cached for the range it covers, from the
address after the page before to its own last address, or to the end on the
last page. Leases Kea has dropped go, and new ones appear, when their range
is read again, so the lease series lag Kea by up to about the refresh
interval. `kea_exporter_lease_table_read_time_seconds` says when the last
read of the whole table ended.

A page that fails leaves the leases read before it standing, and `kea_up`
at 1. Those series grow older while pages keep failing, which the read time
shows; dropping them instead would show every client gone, and Kea down,
when it is the lease commands that failed.
`kea_command_up{command="lease4-get-page"}` reports the failure.

A page is merged by copying the cached leases, so one read of n leases in
pages of p copies about n^2/p of them, which is why a page holds 1,000
leases at least. A larger page costs Kea more instead: its memfile backend
walks a page in time that grows with the square of the page's size, and in
one run on Kea 3.2.1 with 50,000 leases a page of 1,000 took about 10 ms
and a page of 10,000 about 770 ms. So the default page is the smallest
allowed. The MySQL and PostgreSQL backends read a page with a database
query on the address instead, whose cost was not measured.

Not now: Kea pushing each lease change to the exporter as an HA backup
peer. It would follow changes within about a second, but it misses
reclaimed leases, needs a backup peer in every relationship, and has the
exporter accept commands; it is on the roadmap as a later opt-in source.
Rejected: following the memfile backend's CSV file, which works for that
backend only, and only on Kea's host.

## A lease series lives as long as its lease

Each lease in use is one series, `kea_dhcp4_lease_expiry_time_seconds`.
Leases in other states are left out: a declined address is held back from
clients, and a reclaimed or released lease is history. A lease past its
expiry that Kea has not yet reclaimed stays until a page no longer shows it
in use: its value says it has expired, and Kea counts it in
`assigned-addresses` until then.

The value is when the lease expires, not 1. A renewal then changes the
value, not the labels, so renewals start no new series, and both the
renewal and the expiry can be read from the series.

The client identifier is a label because Kea finds a client's lease by it
ahead of the MAC, and it can outlive a changed MAC: systemd-networkd, for
one, derives it from the machine ID by default. `subnet` is the same label
as on the per-subnet metrics, so the two join
([every label](../reference/metrics.md)).

An address has one lease at a time, so there is one series per address at
most, bounded by the addresses Kea can lease in its subnets, however often
clients change their MAC. A series starts and ends with its lease, and with
a reassignment or a new hostname; on a guest network where clients
randomise their MAC, that is a series per visit.

Exporting leases puts every client's MAC, client identifier and hostname in
`/metrics` and in Prometheus's storage, which is one reason the export is
off by default; the other is the size every lease adds to every scrape
([sizing it](../how-to/run.md#export-leases)).

## Which peer exports leases

The peers of an HA pair keep each other's lease tables in step, so each holds
every lease. With `--lease-export=all` each peer's exporter exports them all,
as Prometheus advises for a system with master election: monitor each
instance and deal with which one is in charge in Prometheus
([Writing exporters](https://prometheus.io/docs/instrumenting/writing_exporters/#deployment);
[how](../how-to/query.md#finding-leases)). With `--lease-export=active` each
peer exports only the leases it answers for, so across the pair a lease is
usually one series and no query has to drop the `instance`; the windows in
which it is two series, or none, are below.

Which leases a peer answers for is the HA hook's own rule for a lease:

- A lease belongs to the primary's scope. In load-balancing it belongs to the
  primary's or the secondary's, by the RFC 3074 hash of the lease's client
  identifier, or of its MAC when it has none; a lease with neither is in no
  scope.
- A peer exports a lease while it serves that scope, as `status-get` reports
  its scopes. A standby serves none until its partner is down or in
  maintenance, and then the primary's; a backup never serves one. In
  load-balancing, a peer whose partner is down serves both peers' scopes.
  Taking a partner's scope over when it goes down needs `auto-failover`, on
  by default, unless the partner went down from maintenance.
- Without the HA hook a peer exports every lease. With several relationships,
  in hub-and-spoke, it exports every lease while it serves the scope of any
  relationship: a lease's relationship is its subnet's, which `status-get`
  does not say, so a hub that serves one spoke's scope also exports the
  other spokes' leases until that spoke is back. A spoke whose subnets do
  not name their relationship with `ha-server-name` holds the other spokes'
  leases too, since it takes every lease the hub sends it when they
  synchronize, and so exports them for as long as it holds them; Kea
  recommends setting `ha-server-name` on a spoke's subnets.

Every peer reads the whole lease table whether or not it serves, so a standby
that takes over exports the leases at once, from what it read, rather than a
refresh interval later. A standby answers no clients, so the reads cost its
Kea little.

The scopes are those `status-get` reports in the same scrape. Overlapping
scrapes each pick their leases by their own `status-get`; one that finds
another reading the lease table picks from the leases read so far by its own
`status-get`. A scrape in which `status-get` fails, or its HA list cannot be
read, exports no lease: a server whose Kea has stopped answering cannot say
what it serves, and its partner may be taking its leases over, so exporting
the leases it served before would count each one twice for as long as the
outage lasts. The cost is a scrape without lease series when a `status-get`
fails on its own.

A lease is exported by every peer whose last scrape found it serving the
lease's scope, so by two peers or by none at times. Each exporter picks by
its own last scrape, so for up to a scrape interval after a handover one may
still pick by the scopes it had. Kea itself also hands a scope over through
states that serve none, such as `waiting`, `syncing` and `ready`. Two peers
export the same lease for longer when both report serving its scope: when
one has taken the other for down while the other's Kea still answers its own
exporter, because its clients no longer reach it but its exporter does, or
because the two are cut off from each other with `max-unacked-clients` 0;
when the `ha-scopes` command hands both the same scope; and for a hub or a
spoke without `ha-server-name`, as above.

The hash places a lease, not the query that made it. Kea hashes a query by its
client identifier, but keeps a lease's client identifier only while the
subnet's `match-client-id` is true, its default. With it false, a lease is
placed by its MAC, so the peer that exports it need not be the peer that
answered the client; each lease still has one owning peer.

Rejected: exporting every lease from any peer that serves a scope, which in
load-balancing, where both peers serve, would be `all` again; keeping the
scopes of the last `status-get` read when one fails, which counts every
lease twice while a partner takes over from a server whose Kea stopped; and
keeping the scopes between scrapes at all, which lets overlapping scrapes
pick their leases by each other's `status-get`.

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

On each `/metrics` request the exporter POSTs the control commands of its
scrapers to the `kea-dhcp4` HTTP control socket and translates the replies.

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
runs out of time still reports the commands it could not finish as failed
rather than nothing, with `kea_up` 0 when any of them has nothing to stand
in for it (leases read earlier stand in for a lease page, and subnet
identity read earlier for a subnet command). Nobody has to work out a
budget per command. A scrape whose client goes away takes its round with
it, and its cancelled commands are neither logged nor counted in
`kea_scrape_errors_total`: they say nothing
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
