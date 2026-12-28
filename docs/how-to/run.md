# Running the exporter

How to build and run the exporter, from source or as a container. Every flag
is in the [configuration reference](../reference/configuration.md).

## Build

```bash
go build -o kea-prom-exporter .
```

## Run

Configuration comes from flags or environment variables; env vars are usually
easier in containers.

```bash
# Reads the control-socket password from a file, so it never appears in the
# environment or in `docker inspect`.
./kea-prom-exporter \
  --listen=:9547 \
  --kea-url=http://127.0.0.1:8001/ \
  --kea-user=kea-ops \
  --kea-password-file=/etc/kea/control-password
```

Equivalent environment form:

```bash
LISTEN=:9547 \
KEA_URL=http://127.0.0.1:8001/ \
KEA_USER=kea-ops \
KEA_PASSWORD_FILE=/etc/kea/control-password \
./kea-prom-exporter
```

On `SIGTERM` or `SIGINT` the exporter stops accepting connections and lets
in-flight scrapes finish before exiting. The grace period is the effective
`--kea-timeout` (`10s` when it is zero or less) plus one second, the longest a
scrape may take to be answered and written out. Docker and Docker Compose wait
10 seconds by default before they kill a container, which is less than that,
so set `docker run --stop-timeout` or Compose's `stop_grace_period` above the
grace if a scrape in flight at shutdown should still be answered. The
exporter exits 0 even if the grace expires; a slow shutdown is not a crash.
Each scrape's response must be written within its limit plus one second, so a
scraper that stops reading cannot hold its connection open longer.

## Scrape several Keas

One exporter can serve several Keas, each scraped by its name. Where you can,
run one exporter beside each Kea instead: when a shared exporter or its host
fails, every Kea it serves goes dark at once.

1. Make each Kea's control socket reachable from the exporter. Kea listens on
   the local host by default, so set the socket's `socket-address`. Use
   `socket-type: https`, or keep both on a network you trust, since `http`
   sends the password in the clear. The exporter has no client certificate to
   show, so an `https` socket needs `cert-required: false`. For certificates
   of a CA of your own, name its file in the exporter's `SSL_CERT_FILE`
   variable.
2. Put each password in a file of its own, readable by the exporter.
3. List the Keas in a [targets file](../reference/configuration.md#targets-file):

   ```yaml
   targets:
     kea1:
       url: https://kea1.example.net:8001/
       user: kea-ops
       password_file: /run/secrets/kea1-password
     kea2:
       url: https://kea2.example.net:8001/
       user: kea-ops
       password_file: /run/secrets/kea2-password
   ```

4. Start the exporter with `--targets-file=targets.yaml`
   (`TARGETS_FILE=targets.yaml`) and without `--kea-url` or the other flags
   for one Kea. It logs `target served` for each.
5. Check `curl 'http://127.0.0.1:9547/probe?target=kea1'`: `kea_up` is 1.
6. Point Prometheus at the names ([how](scrape.md#several-keas)).

To change the file or a password, restart the exporter.
`kea_scrape_errors_total` then starts again from 0, and the leases and subnet
identity are read anew.

## Export leases

The exporter can export each lease in use as a series of its own, read from
Kea's lease table a page at a time. It is off by default.

1. Load Kea's lease commands hook in the `Dhcp4` configuration, by file name
   alone, which both supported Kea lines find in their hooks directory:

   ```json
   "hooks-libraries": [
     { "library": "libdhcp_lease_cmds.so" }
   ]
   ```

2. Start the exporter with `--lease-export=active` (`LEASE_EXPORT=active`)
   or `--lease-export=all`. On a Kea without HA the two export the same
   leases, except that `active` exports none in a scrape whose `status-get`
   fails or whose HA list cannot be read. For an HA pair, `active` has each
   peer's exporter export only the leases that peer serves; `all` has both
   export every lease, and queries then drop the `instance`
   ([which to choose](../explanation/metrics.md#which-peer-exports-leases)).
   `--lease-refresh-interval` (default `5m`) is how long one read of the
   whole table is spread over, and `--lease-page-size` (default `1000`) how
   many leases each request asks for.
3. Check `kea_exporter_lease_table_read_time_seconds`: it appears once the
   first read of the whole table has ended. A page that fails sets
   `kea_command_up{command="lease4-get-page"}` to 0 and is logged at `ERROR`;
   when Kea lacks the hook, the error says which hook the lease export needs.

Each lease series carries the client's address, MAC address, client
identifier and hostname, all kept for Prometheus's whole retention, and a
client identifier can outlive a changed MAC address
([why](../explanation/metrics.md#a-lease-series-lives-as-long-as-its-lease)).
Export leases only where that is acceptable.

Every lease is in every scrape, about 170 bytes each, so 50,000 leases make a
response of about 8.5 MB. Set the scrape job's `sample_limit` and
`body_size_limit` above what your lease table needs, or Prometheus fails the
scrape.

## Export subnet identity

The exporter can export each subnet's prefix, shared network and chosen
user-context values as `kea_dhcp4_subnet_info`, for queries to join onto the
per-subnet series by subnet ID. It is off by default.

1. Load Kea's subnet commands hook in the `Dhcp4` configuration:

   ```json
   "hooks-libraries": [
     { "library": "libdhcp_subnet_cmds.so" }
   ]
   ```

   Without it the exporter reads identity from `config-get`, Kea's whole
   configuration, secrets included, and logs a warning saying so
   ([why the hook is preferred](../explanation/metrics.md#without-the-subnet-hook-keas-whole-configuration-is-read)).
2. Start the exporter with `--subnet-info` (`SUBNET_INFO=true`).
   `--subnet-info-refresh-interval` (default `5m`) is how long after one
   read of identity the next is due. Kea logs every command it receives at
   INFO, and `subnet4-list` and `subnet4-get` each log a second line, so a
   short interval fills Kea's log.
3. To export user-context values, name their keys in `--subnet-info-labels`,
   separated by commas, such as `--subnet-info-labels=site,vlan`. Each
   becomes a label named `context_` followed by the key. Choose keys whose
   values are few and rarely change: each value is kept for Prometheus's
   whole retention, and a changed one starts a new series. A key with a
   character a label name cannot hold is renamed
   ([how](../reference/configuration.md)), and the renaming logged at start.
4. Check `kea_exporter_subnet_info_read_time_seconds`: it appears once
   identity is first read. The log line `reading subnet identity`, or the
   warning when it is read from `config-get`, names the commands it is read
   with. A failed read sets that command's `kea_command_up` to 0 and is
   logged at `ERROR`, while the identity read earlier is still exported.

## Export per-pool statistics

The exporter can export the capacity, use and lease counters of each
subnet's pools, in the `_by_pool` families of the
[metric reference](../reference/metrics.md). It is off by default.

1. If subnets were added or changed by command since Kea loaded its
   configuration file, save them to it with `config-write`: loading the file
   later drops whatever it does not hold. `config-write` replaces the file
   with the running configuration, without its comments, so run it before
   editing the file, not after.
2. Give each pool a `pool-id` of its own, 1 or higher, in the file's `Dhcp4`
   configuration. Kea counts pools with the same pool-id in a subnet
   together, and every pool without one under 0:

   ```json
   "pools": [
     { "pool": "192.0.2.10 - 192.0.2.99", "pool-id": 1 },
     { "pool": "192.0.2.150 - 192.0.2.199", "pool-id": 2 }
   ]
   ```

   Give one to every pool of the subnet: after a configuration change Kea
   also counts leases outside every pool under 0, so a pool left at 0 can show
   more addresses assigned than it holds.
3. Check the file with `kea-dhcp4 -T <file>`, then load it, with
   `config-reload` or by restarting Kea. A Kea restarted with a file it
   refuses serves no one.
4. If the subnet already had leases, load the file once more when every lease
   from before has been renewed or has ended: after the longest valid
   lifetime, or after `decline-probation-period`, 24 hours by default, if that
   is longer and an address was declined. Until then the pools' assigned and
   declined addresses are too low, and can be below 0. With Kea's memfile
   lease database, the lowest pool-id with leases can stay 1 too low even then
   ([why](../explanation/metrics.md#leases-move-to-a-new-pool-id-late)).

   In an HA pair, give both servers the same pool-ids, count the wait from
   when the second has loaded them, and load the file again on both: each
   stores the pool-id its partner sends with a lease.
5. Start the exporter with `--pool-statistics` (`POOL_STATISTICS=true`).
6. Check `kea_dhcp4_addresses_capacity_by_pool`: it has a series for each
   pool-id of each subnet. A subnet that has pools but no series is one whose
   pools' capacities do not add up to its own, as after a `subnet4-add`
   ([why](../explanation/metrics.md#per-pool-gauges-kea-counts-again)).
   Loading the file again puts them right, once the added subnet is saved to
   it as in step 1.

What to ask of them is in
[Querying the metrics](query.md#how-full-each-pool-is).

## Docker

The released images, their tags and the command to run one are in the
[README's quick start](../../README.md#quick-start).

Under Kubernetes `PodSecurity: restricted` no `securityContext` override is
needed; the image already declares a non-root user.

To build the image yourself, `docker build -t kea-prom-exporter:dev .` and run
that tag in the quick start's command. Multi-arch build:

```bash
REGISTRY=registry.example.com/you   # where your build goes, not Docker Hub's
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION=dev --build-arg REVISION="$(git rev-parse HEAD)" \
  -t "$REGISTRY/kea-prom-exporter:dev" --push .
```

Without those build args the image reports `version=dev revision=unknown`:
`.dockerignore` keeps `.git` out of the build context, so Go cannot stamp the
revision itself. The release workflow supplies both automatically.
