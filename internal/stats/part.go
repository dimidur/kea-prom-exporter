package stats

// The statistic-get-all part of a scrape: sending the command, and what each
// statistic in its reply becomes.
//
// One reason to change: what the exporter makes of a statistic in Kea's
// reply.

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatisticGetAll is the control command this part sends.
const cmdStatisticGetAll = "statistic-get-all"

// part is the statistic-get-all part of a scrape: where what it cannot read
// is noted, and where it logs.
type part struct {
	unhandled *scrape.UnhandledKeys
	log       *slog.Logger
}

// NewPart returns the statistic-get-all part of a scrape, logging to log.
func NewPart(log *slog.Logger) scrape.Part {
	return &part{
		unhandled: &scrape.UnhandledKeys{
			Gauge:     unhandledStatistics,
			Log:       log,
			Message:   "unhandled statistic; extend the statistics mapping to handle it",
			Attribute: "statistic",
		},
		log: log,
	}
}

// Command is the control command this part sends.
func (p *part) Command() string { return cmdStatisticGetAll }

// Describe sends the metric of every statistic the part exports, and the
// count of those it cannot read.
func (p *part) Describe(out chan<- *prometheus.Desc) {
	for _, exported := range exportedMetrics() {
		out <- exported.desc
	}
	out <- unhandledStatistics
}

// Scrape sends statistic-get-all and a metric for each statistic it
// reports, then the count of statistics it could not read, whether the
// command succeeded or not. It returns the error if the command failed or its
// reply did not decode.
func (p *part) Scrape(ctx context.Context, statisticGetAll scrape.BoundCommand, out chan<- prometheus.Metric) error {
	defer p.unhandled.Emit(out)
	// Kea returns: {"<stat-name>": [[value, "timestamp"], ...]}.
	stats, err := scrape.Send[map[string]json.RawMessage](ctx, statisticGetAll)
	if err != nil {
		return err
	}
	configured := configuredSubnets(stats)
	for key, samples := range stats {
		p.emitStat(out, key, samples, configured)
	}
	return nil
}

// emitStat translates one statistic, its samples as Kea reported them, into at
// most one metric. What the key means is decided first, so only an exported
// statistic has its value read.
func (p *part) emitStat(out chan<- prometheus.Metric, key string, samples json.RawMessage, configured map[string]struct{}) {
	stat := classify(key)
	switch stat.kind {
	case kindUnmapped:
		p.unhandled.Note(key)
	case kindIgnored:
		// Deliberately not exported.
	case kindExported:
		// The assigned gauge of a subnet missing from configured is left out
		// before its value is read.
		if isRemovedSubnetGauge(stat, configured) {
			return
		}
		p.emitSample(out, key, samples, stat)
	}
}

// emitSample sends the metric stat describes for key, from the newest of its
// samples.
func (p *part) emitSample(out chan<- prometheus.Metric, key string, samples json.RawMessage, stat class) {
	value, held := newestSample(samples)
	switch held {
	case sampleNumber:
		out <- prometheus.MustNewConstMetric(stat.metric.desc, stat.metric.typ, value, stat.labels...)
	case sampleMissing:
		// The mapping is complete and there is simply no value this scrape,
		// so it is left out rather than exported as 0, and not counted as
		// unhandled. Logged every scrape, so the log shows when it returns.
		p.log.Debug("statistic has no value; not exported this scrape", "statistic", key)
	case sampleUnreadable:
		// A mapped statistic Kea now reports as something other than a
		// number, such as a string or a duration: drift the unhandled count
		// exists to surface.
		p.unhandled.Note(key)
	}
}
