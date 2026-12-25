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

// start starts a refresh through recorder when one is due, as
// subnetRefresher describes, logging to log: it sends the commands of the
// read that cannot be left for later, and returns the read, whose calls, if
// any, are left to send, true, and the error of a command that failed. It
// returns false when no refresh is due. The slot must be held until the
// refresh is settled.
func (r *subnetRefresher) start(ctx context.Context, recorder *outcomeRecorder, log *slog.Logger) (subnetRead, bool, error) {
	if !r.pending && !r.pace.AllowN(r.now(), 1) {
		return subnetRead{}, false, nil
	}
	cached, _ := r.cache.load()
	read, err := r.reader.read(ctx, recorder, cached.hash, log)
	return read, true, err
}

// settle stores what a refresh found, read and err being where its read
// stopped, its calls sent or not, and the error that stopped it: the
// identity read, the configuration found unchanged, or nothing while the
// read is pending or failed, and when the next refresh is due. It returns
// err.
func (r *subnetRefresher) settle(read subnetRead, err error) error {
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
