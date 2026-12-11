package collect

// A yes-or-no as a gauge value: 1 or 0.
//
// One reason to change: the value a yes or a no is exported as.

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
