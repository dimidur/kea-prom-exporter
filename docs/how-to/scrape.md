# Scraping it

How to point a scraper at the exporter.

Prometheus:

```yaml
scrape_configs:
  - job_name: kea-exporter
    scrape_interval: 60s
    static_configs:
      - targets: ["kea-host:9547"]
```

Grafana Alloy:

```hcl
prometheus.scrape "kea_exporter" {
  targets         = [{ "__address__" = "host-gateway:9547", "job" = "kea-exporter" }]
  scrape_interval = "60s"
  forward_to      = [prometheus.remote_write.central.receiver]
}
```

## Several Keas

An exporter with a targets file ([how](run.md#scrape-several-keas)) serves
each Kea at `/probe?target=<name>`, and its own metrics at `/metrics`. Scrape
each name in the file, and the exporter itself once. The Kea's name becomes
its `instance`.

Prometheus:

```yaml
scrape_configs:
  - job_name: kea
    scrape_interval: 60s
    metrics_path: /probe
    static_configs:
      - targets: [kea1, kea2]        # the names in the targets file
    relabel_configs:
      - source_labels: [__address__]
        target_label: __param_target
      - source_labels: [__param_target]
        target_label: instance
      - target_label: __address__
        replacement: exporter-host:9547
  - job_name: kea-exporter
    scrape_interval: 60s
    static_configs:
      - targets: ["exporter-host:9547"]
```

Grafana Alloy:

```hcl
prometheus.scrape "kea" {
  metrics_path = "/probe"
  targets = [
    { "__address__" = "exporter-host:9547", "__param_target" = "kea1", "instance" = "kea1", "job" = "kea" },
    { "__address__" = "exporter-host:9547", "__param_target" = "kea2", "instance" = "kea2", "job" = "kea" },
  ]
  scrape_interval = "60s"
  forward_to      = [prometheus.remote_write.central.receiver]
}

prometheus.scrape "kea_exporter" {
  targets         = [{ "__address__" = "exporter-host:9547", "job" = "kea-exporter" }]
  scrape_interval = "60s"
  forward_to      = [prometheus.remote_write.central.receiver]
}
```

A name the targets file does not list is answered 404, which shows as `up` 0
with that status in the target's error. A Kea that fails shows as `kea_up` 0.
