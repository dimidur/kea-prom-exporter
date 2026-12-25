package collect

// When Kea's subnet identity is read again, and who reads it.
//
// One reason to change: when a refresh of subnet identity is due, or who
// may run it.

import (
	"context"
	"log/slog"
	"time"

	"golang.org/x/time/rate"
)

// subnetRefresher refreshes the cached subnet identity: it reads the
// identity as its subnetSourceReader does and stores what it read. Until a
// refresh first succeeds every one is due, so identity is read as soon as
// Kea can give it; after that one is due an interval after the last
// refresh that succeeded or failed, and at once after one whose read was
// cut short by the round's deadline. One holder of its slot at a time may
// refresh. Make one with newSubnetRefresher; the zero value is not usable.
type subnetRefresher struct {
	slot

	cache    *subnetCache
	family   subnetInfo
	interval time.Duration
	now      func() time.Time

	// The fields below are touched only by the slot's holder.

	pace   *rate.Limiter
	reader *subnetSourceReader
	// pending is whether the last refresh's read was cut short, so the
	// next is due at once.
	pending bool
}

// newSubnetRefresher returns the subnetRefresher that stores the identity
// reader reads in cache, as series of family, every interval, reading the
// time from now.
func newSubnetRefresher(cache *subnetCache, family subnetInfo, reader *subnetSourceReader, interval time.Duration, now func() time.Time) *subnetRefresher {
	return &subnetRefresher{
		slot:     newSlot(),
		cache:    cache,
		family:   family,
		interval: interval,
		now:      now,
		pace:     rate.NewLimiter(rate.Inf, 1),
		reader:   reader,
	}
}

// refresh refreshes the cached identity through recorder when a refresh is
// due, as subnetRefresher describes, logging to log. A command that fails
// ends the refresh with its error, which recorder has recorded. The slot
// must be held.
func (r *subnetRefresher) refresh(ctx context.Context, recorder *outcomeRecorder, log *slog.Logger) error {
	if !r.pending && !r.pace.AllowN(r.now(), 1) {
		return nil
	}
	cached, _ := r.cache.load()
	read, err := r.reader.read(ctx, recorder, cached.hash, log)
	r.pending = err == nil && read.state == subnetReadPending
	now := r.now()
	if err != nil {
		if r.pace.Limit() != rate.Inf {
			r.pace = limiterEmptiedAt(rate.Every(r.interval), 1, now)
		}
		return err
	}
	switch read.state {
	case subnetReadDone:
		r.cache.store(newSubnetSnapshot(r.family, read.subnets, read.hash, now))
	case subnetReadUnchanged:
		r.cache.confirm(now)
	case subnetReadPending:
		return nil
	}
	r.pace = limiterEmptiedAt(rate.Every(r.interval), 1, now)
	return nil
}
