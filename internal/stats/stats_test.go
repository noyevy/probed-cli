package stats

import (
	"math"
	"testing"
)

func TestPercentile(t *testing.T) {
	xs := []float64{5, 1, 4, 2, 3}
	if got := Percentile(xs, 50); got != 3 {
		t.Fatalf("p50=%v", got)
	}
	if got := Percentile(xs, 0); got != 1 {
		t.Fatalf("p0=%v", got)
	}
	if got := Percentile(xs, 100); got != 5 {
		t.Fatalf("p100=%v", got)
	}
	if got := Percentile([]float64{0, 10}, 95); got != 9.5 {
		t.Fatalf("interp=%v", got)
	}
	if Percentile(nil, 50) != 0 {
		t.Fatal("empty")
	}
	if PercentileSorted([]float64{1, 2}, math.NaN()) != 0 {
		t.Fatal("NaN percentile")
	}
}

func TestMeanStdJitter(t *testing.T) {
	xs := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	if Mean(xs) != 5 || StdDev(xs) != 2 {
		t.Fatalf("mean=%v sd=%v", Mean(xs), StdDev(xs))
	}
	if j := Jitter([]float64{10, 12, 10, 14}); j != 8.0/3 {
		t.Fatalf("jitter=%v", j)
	}
	if Round(1.23456, 2) != 1.23 {
		t.Fatal("round")
	}
	if v := Round(-0.0001, 2); v != 0 || math.Signbit(v) {
		t.Fatalf("negative zero: %v", v)
	}
	if Round(math.NaN(), 2) != 0 || Round(math.Inf(1), 2) != 0 {
		t.Fatal("NaN/Inf round")
	}
}
