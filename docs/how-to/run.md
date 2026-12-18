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
