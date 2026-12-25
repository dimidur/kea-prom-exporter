package collect

// What the replies of one round said that a scraper later in the same round
// reads.
//
// One reason to change: what one scraper's replies hand to another within a
// round.

// roundReadings is what the replies of one round said that a scraper later
// in the same round reads. Each round has its own, so no round reads
// another's. The zero value has read nothing.
type roundReadings struct {
	// haList is the HA list of the round's status-get, read only when
	// haListRead holds.
	haList []relationship
	// haListRead is whether the round's status-get was answered with an HA
	// list that could be read.
	haListRead bool
}
