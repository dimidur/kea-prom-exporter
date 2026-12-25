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
Each `/metrics` response must be written within its scrape's limit plus one
second, so a scraper that stops reading cannot hold its connection open
longer.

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
