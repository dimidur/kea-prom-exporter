package status

// How a yes-or-no Kea reports is exported: as a gauge of 1 or 0.
//
// One reason to change: the value a yes or a no is exported as.

// oneIf is 1 when value holds and 0 when it does not.
func oneIf(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
