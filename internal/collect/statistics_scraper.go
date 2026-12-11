package collect

// The statistic-get-all scraper: sending the command, and what each
// statistic in its reply becomes.
//
// One reason to change: what the exporter makes of a statistic in Kea's
// reply.

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatisticGetAll is Kea's control command that returns every statistic.
const cmdStatisticGetAll = "statistic-get-all"

// StatisticsScraper scrapes statistic-get-all: where what it cannot read is
// noted, and where it logs. Make one with NewStatisticsScraper; the zero
// value is not usable.
type StatisticsScraper struct {
	unhandled *unhandledKeys
	log       *slog.Logger
}

// NewStatisticsScraper returns the statistic-get-all scraper, logging to log.
func NewStatisticsScraper(log *slog.Logger) StatisticsScraper {
	return StatisticsScraper{unhandled: newUnhandledStatisticKeys(log), log: log}
}

// Command is the control command this scraper sends.
func (StatisticsScraper) Command() string { return cmdStatisticGetAll }

// Describe sends the metric of every statistic the scraper exports, and the
// count of those it cannot read.
func (StatisticsScraper) Describe(out chan<- *prometheus.Desc) {
	for _, exported := range exportedStatisticMetrics() {
		out <- exported.desc
	}
	out <- unhandledStatistics
}

// Scrape sends statistic-get-all and a metric for each statistic it
// reports, then the count of statistics it could not read, whether the
// command succeeded or not. It returns the error if the command failed or its
// reply did not decode.
func (s StatisticsScraper) Scrape(ctx context.Context, statisticGetAll Command, out chan<- prometheus.Metric) error {
	defer s.unhandled.Emit(out)
	// Kea returns: {"<stat-name>": [[value, "timestamp"], ...]}.
	stats, err := Send[map[string]json.RawMessage](ctx, statisticGetAll)
	if err != nil {
		return err
	}
	configured := configuredSubnets(stats)
	for key, samples := range stats {
		s.emitStat(out, key, samples, configured)
	}
	return nil
}

// emitStat translates one statistic, its samples as Kea reported them, into at
// most one metric. What the key means is decided first, so only an exported
// statistic has its value read.
func (s StatisticsScraper) emitStat(out chan<- prometheus.Metric, key string, samples json.RawMessage, configured map[string]struct{}) {
	classified := classifyStatistic(key)
	switch classified.treatment {
	case statisticTreatmentUnmapped:
		s.unhandled.Note(key)
	case statisticTreatmentNotExported:
		// Deliberately not exported.
	case statisticTreatmentExported:
		// The assigned gauge of a subnet missing from configured is left out
		// before its value is read.
		if isRemovedSubnetGauge(classified, configured) {
			return
		}
		s.emitSample(out, key, samples, classified)
	}
}

// emitSample sends the metric classified describes for key, from the newest
// of its samples.
func (s StatisticsScraper) emitSample(out chan<- prometheus.Metric, key string, samples json.RawMessage, classified statisticClassification) {
	value, held := newestSample(samples)
	switch held {
	case sampleNumber:
		out <- prometheus.MustNewConstMetric(classified.metric.desc, classified.metric.typ, value, classified.labels...)
	case sampleMissing:
		// The mapping is complete and there is simply no value this scrape,
		// so it is left out rather than exported as 0, and not counted as
		// unhandled. Logged every scrape, so the log shows when it returns.
		s.log.Debug("statistic has no value; not exported this scrape", "statistic", key)
	case sampleUnreadable:
		// A mapped statistic Kea now reports as something other than a
		// number, such as a string or a duration: drift the unhandled count
		// exists to surface.
		s.unhandled.Note(key)
	}
}
