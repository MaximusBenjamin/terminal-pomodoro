package common

import "testing"

func TestHours(t *testing.T) {
	for seconds, want := range map[int]string{
		-5: "0h", 0: "0h", 1: "<0.1h", 179: "<0.1h", 180: "0.1h", 1800: "0.5h", 3600: "1.0h", 3780: "1.1h", 3779: "1.0h",
		10080: "2.8h", 359819: "99.9h", 359820: "100.0h", 3599820: "1,000.0h", 4106160: "1,140.6h", 36180360: "10,050.1h",
	} {
		if got := Hours(float64(seconds) / 3600); got != want {
			t.Errorf("%d seconds: %q, want %q", seconds, got, want)
		}
	}
	// Three sessions of 1h 03m are 3.2h, not three times 1.1h; and the same
	// time reads the same however it was added up.
	sum := 0.0
	for range 63 {
		sum += 3.0 / 60
	}
	if got := Hours(sum); got != "3.2h" || Hours(3.15) != got {
		t.Errorf("3h 09m is %q and %q", got, Hours(3.15))
	}
}
