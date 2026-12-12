package collecttest

import "testing"

// Tests for unmapped_statistics.go: the mapping's known gaps.

func TestMaskIndexesWritesEveryIndexAsN(t *testing.T) {
	// UnmappedStatistics lists a per-subnet or per-pool statistic once, not
	// once per subnet, so every index is written the same way.

	// Arrange
	const key = "subnet[12].pool[0].some-statistic"

	// Act
	got := MaskIndexes(key)

	// Assert
	if want := "subnet[N].pool[N].some-statistic"; got != want {
		t.Errorf("MaskIndexes = %q, want %q", got, want)
	}
}
