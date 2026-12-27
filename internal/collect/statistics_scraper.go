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

// statisticsScraper scrapes statistic-get-all, counting what it cannot read
// in counter and exporting statistics as options say. Make one with
// newStatisticsScraper; the zero value is not usable.
type statisticsScraper struct {
	counter unhandledCounter
	options StatisticsOptions
}

// newStatisticsScraper returns the statistic-get-all scraper, counting each
// statistic it cannot read in counter and exporting statistics as options
// say.
func newStatisticsScraper(counter unhandledCounter, options StatisticsOptions) statisticsScraper {
	return statisticsScraper{counter: counter, options: options}
}

// Commands is statistic-get-all, the control command this scraper sends.
func (statisticsScraper) Commands() []string { return []string{cmdStatisticGetAll} }

// Describe sends the metric of every statistic the scraper exports, those of
// each subnet's pools only when options say to export them, and the count of
// those it cannot read.
func (s statisticsScraper) Describe(out chan<- *prometheus.Desc) {
	for _, exported := range exportedStatisticMetrics() {
		if exported.perPool && !s.options.ExportPools {
			continue
		}
		out <- exported.desc
	}
	s.counter.Describe(out)
}

// Scrape sends statistic-get-all through recorder and a metric for each
// statistic it reports, those of each subnet's pools only when options say
// to export them, then, unless options say not to, a 0 for each
// statistic unreportedZeros finds Kea has not reported for a configured
// subnet, then the count of statistics it could not read, whether the
// command succeeded or not. It logs to log. A reply that does not decode
// fails the command, and sends no zero. It has no read to stop between
// calls.
func (s statisticsScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, _ *roundReadings, out chan<- prometheus.Metric, log *slog.Logger) pagedRead {
	defer s.counter.Emit(out)
	// Kea returns: {"<stat-name>": [[value, "timestamp"], ...]}.
	stats, err := decode[map[string]json.RawMessage](ctx, recorder, cmdStatisticGetAll)
	if err != nil {
		return nil
	}
	reply := statisticsReply{
		out:        out,
		unhandled:  unhandledStatistics.newNoter(s.counter, log),
		log:        log,
		configured: configuredSubnets(stats),
	}
	if s.options.ExportPools {
		reply.exportPools = true
		reply.configuredPools = configuredPools(stats)
		reply.unbalanced = unbalancedSubnets(stats)
		for id, balance := range reply.unbalanced {
			attrs := []any{"subnet", id, "capacities_read", balance.read}
			if balance.read {
				attrs = append(attrs, "pools_capacity", balance.pools, "subnet_capacity", balance.subnet)
			}
			log.Debug("per-pool capacity and assigned gauges left out; the pools' capacities do not add up to the subnet's", attrs...)
		}
	}
	for key, samples := range stats {
		reply.emitStat(key, samples)
	}
	if !s.options.OmitAllocationFailureZeros {
		for _, key := range unreportedZeros(stats, reply.configured) {
			reply.emitValue(classifyStatistic(key), 0)
		}
	}
	return nil
}

// statisticsReply is one reply of statistic-get-all being read: where its
// metrics are sent, what notes the statistics it cannot read, where it logs,
// the subnets it reports configured, whether the statistics of each subnet's
// pools are exported, and if so the pools it reports configured and the
// subnets whose pools' capacities do not add up to their own.
type statisticsReply struct {
	out             chan<- prometheus.Metric
	unhandled       noter
	log             *slog.Logger
	configured      map[string]struct{}
	exportPools     bool
	configuredPools map[poolID]struct{}
	unbalanced      map[string]poolBalance
}

// leavesOut reports whether the reply leaves out the statistic classified,
// an exported one: one of a subnet's pools while those are not exported,
// the assigned gauge of a subnet missing from configured, a gauge of a pool
// missing from configuredPools, or the capacity or assigned gauge of a pool
// of a subnet in unbalanced.
func (r statisticsReply) leavesOut(classified statisticClassification) bool {
	return (classified.metric.perPool && !r.exportPools) ||
		isRemovedSubnetGauge(classified, r.configured) ||
		isPoolGaugeWithoutCapacity(classified, r.configuredPools) ||
		isUnbalancedPoolGauge(classified, r.unbalanced)
}

// emitStat translates one statistic, its samples as Kea reported them, into at
// most one metric. What the key means is decided first, so only an exported
// statistic has its value read.
func (r statisticsReply) emitStat(key string, samples json.RawMessage) {
	classified := classifyStatistic(key)
	switch classified.treatment {
	case statisticTreatmentUnmapped:
		r.unhandled.Note(key)
	case statisticTreatmentNotExported:
		// Deliberately not exported.
	case statisticTreatmentExported:
		// Left out before its value is read.
		if r.leavesOut(classified) {
			return
		}
		r.emitSample(key, samples, classified)
	}
}

// emitSample sends the metric classified describes for key, from the newest
// of its samples.
func (r statisticsReply) emitSample(key string, samples json.RawMessage, classified statisticClassification) {
	value, held := newestSample(samples)
	switch held {
	case sampleNumber:
		r.emitValue(classified, value)
	case sampleMissing:
		// The mapping is complete and there is simply no value this scrape,
		// so it is left out rather than exported as 0, and not counted as
		// unhandled. Logged every scrape, so the log shows when it returns.
		r.log.Debug("statistic has no value; not exported this scrape", "statistic", key)
	case sampleUnreadable:
		// A mapped statistic Kea now reports as something other than a
		// number, such as a string or a duration: drift the unhandled count
		// exists to surface.
		r.unhandled.Note(key)
	}
}

// emitValue sends the metric classified describes, an exported statistic's,
// at value.
func (r statisticsReply) emitValue(classified statisticClassification, value float64) {
	r.out <- prometheus.MustNewConstMetric(classified.metric.desc, classified.metric.typ, value, classified.labels...)
}
