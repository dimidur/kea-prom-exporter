# Configuration

Every flag and its environment variable. How to run the exporter with them is
in [Running the exporter](../how-to/run.md).

Every flag that configures the running exporter has an environment equivalent,
named as the flag in upper case with each `-` as `_`, and an explicit flag
always wins over the environment. A value the environment cannot supply, such
as an unparseable `KEA_TIMEOUT` or an unrecognised `LOG_LEVEL`, is reported at
`WARN` and the default is kept, rather than being applied silently or zeroed.
The exporter takes flags only: a positional argument is refused with exit 2,
as an unknown flag is.

| Flag | Env | Default | Notes |
| --- | --- | --- | --- |
| `--listen` | `LISTEN` | `:9547` | |
| `--kea-url` | `KEA_URL` | `http://127.0.0.1:8001/` | an absolute `http` or `https` URL, checked at startup, else exit 1; `http://` sends basic auth in the clear, so use `https://` for a Kea that is not local; a redirect is not followed: the command fails with its HTTP status, so give the URL Kea itself answers at |
| `--kea-user` | `KEA_USER` | *(empty)* | empty disables basic auth |
| `--kea-password-file` | `KEA_PASSWORD_FILE` | *(empty)* | preferred over the inline form |
| `--kea-password` | `KEA_PASSWORD` | *(empty)* | visible in `docker inspect`, and as a flag to any local user in the process list (`ps`, `/proc/<pid>/cmdline`), so prefer the file |
| `--kea-timeout` | `KEA_TIMEOUT` | `10s` | the longest a **whole scrape** may take, and so each command it sends Kea; a scrape that carries `X-Prometheus-Scrape-Timeout-Seconds` runs under that timeout less `--scrape-timeout-offset` when that is shorter; zero or less means `10s` |
| `--scrape-timeout-offset` | `SCRAPE_TIMEOUT_OFFSET` | `250ms` | taken off Prometheus's scrape timeout, so the answer arrives before Prometheus gives up; an offset as long as that timeout or longer is not taken off; negative means none |
| `--kea-service` | `KEA_SERVICE` | `dhcp4` | only `dhcp4` is implemented |
| `--targets-file` | `TARGETS_FILE` | *(empty)* | path to a [targets file](#targets-file), which lists several Keas, each scraped at `/probe?target=<name>`; refused at startup with exit 1 beside `--kea-url`, `--kea-user`, `--kea-password`, `--kea-password-file` or `--kea-service`, set as a flag or a variable |
| `--log-level` | `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | `LOG_FORMAT` | `text` | `text` or `json` |
| `--lease-export` | `LEASE_EXPORT` | `off` | `off`, `active` or `all`: `all` exports every lease in use, one series each, `active` only those Kea's HA hook says this server serves, every one without the hook, and none in a scrape whose `status-get` fails or whose HA list cannot be read ([which](../explanation/metrics.md#which-peer-exports-leases)); both need Kea's `libdhcp_lease_cmds.so` hook; `off` sends no lease command |
| `--lease-refresh-interval` | `LEASE_REFRESH_INTERVAL` | `5m` | how long one read of Kea's whole lease table is spread over, one read per scrape at most; 0 or less is refused at startup with exit 1 |
| `--lease-page-size` | `LEASE_PAGE_SIZE` | `1000` | leases each `lease4-get-page` asks for, 1000 to 4294967295; fewer than 1000 is refused at startup with exit 1 |
| `--subnet-info` | `SUBNET_INFO` | `false` | exports `kea_dhcp4_subnet_info`, each subnet's identity, read from Kea and cached; with Kea's `libdhcp_subnet_cmds.so` hook from `subnet4-list`, without it from `config-get`, Kea's whole configuration, secrets included; with `--subnet-info-labels` set, one `subnet4-get` per subnet when the configuration changed, as many in each scrape as fit its time, over as many scrapes as that takes; `false` sends no subnet command |
| `--subnet-info-labels` | `SUBNET_INFO_LABELS` | *(empty)* | user-context keys, separated by commas, each a label named `context_` followed by the key, a character a label name cannot hold as `_`; keys that come out alike are numbered `_conflict1`, `_conflict2`, each renaming logged at startup with `--subnet-info`; spaces around a key and empty keys are left out, and a key cannot hold a comma |
| `--subnet-info-refresh-interval` | `SUBNET_INFO_REFRESH_INTERVAL` | `5m` | how long after a read of Kea's subnet identity the next is due; 0 or less is refused at startup with exit 1 |
| `--allocation-failure-zeros` | `ALLOCATION_FAILURE_ZEROS` | `true` | exports each scope and cause of a configured subnet's allocation failures at 0 until Kea counts a failure under it; `false` leaves it out until then, for a server with many subnets |
| `--pool-statistics` | `POOL_STATISTICS` | `false` | exports the statistics of each subnet's pools, by pool-id, in the `_by_pool` families of [the metric reference](metrics.md), from the `statistic-get-all` every scrape sends; `false` exports none of them |
| `--version` | *(none)* | *(none)* | prints build identity and exits; deliberately has no env form |

Credentials in `--kea-url`, as in `http://user:password@host:8001/`, are
accepted as a pair. `--kea-user` replaces both the URL's user and its
password, and takes its password from `--kea-password-file` or
`--kea-password`. Without `--kea-user`, the URL's user takes its password from
`--kea-password-file`, else `--kea-password`, else the URL. A password with no
user is refused at startup. Percent-encode any reserved character in them.

## Targets file

A YAML file of one document, with each Kea under `targets` by its name:

```yaml
targets:
  kea1:
    url: https://kea1.example.net:8001/
    user: kea-ops
    password_file: /run/secrets/kea1-password
  kea2:
    url: http://192.0.2.12:8001/
```

| Key | Needed | Notes |
| --- | --- | --- |
| the name | yes | starts with a letter or digit, then letters, digits, `.`, `_` and `-`; case matters; logged as `target` |
| `url` | yes | as `--kea-url`, but holding no user or password |
| `user` | no | the HTTP basic auth user, with `password_file`; without both, no basic auth is sent |
| `password_file` | with `user` | path to a file containing the password; there is no key for the password itself |

The other flags hold for every target. The file and the password files are
read once, at startup; a change needs a restart. A file that breaks a rule
above, has another key, gives a name or a key twice, or lists no target is
refused with exit 1. The error gives the target or the line, never what the
file says there.

| Request | Answer |
| --- | --- |
| `/probe?target=<name>` | 200 with that Kea's metrics, `kea_up` 0 when Kea fails |
| `/probe` without `target`, or with it empty or repeated | 400 |
| `/probe` with a name the file does not list, or without a targets file | 404 |
| `/metrics` with a targets file | the exporter's own metrics alone |

## Debug logging

`--log-level=debug` additionally names each Kea statistic the exporter has no
mapping for or whose value is not a number, each mapped statistic left out of
a scrape because its value was empty or null, and each `status-get` field the
exporter cannot read, or state it does not know, as `field=`. The unhandled
ones are always counted, in `kea_exporter_unhandled_statistics` and
`kea_exporter_unhandled_status_fields`, so drift after a Kea upgrade is
visible without turning debug logging on. It also logs each refused `/probe`
request, by the reason and never by what was asked for.
