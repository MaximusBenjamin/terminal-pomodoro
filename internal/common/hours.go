package common

import (
	"fmt"
	"math"
)

// Hours writes a studied time in hours with one decimal: "0.5h", "1,140.6h".
// None is "0h", and less than the decimal shows is "<0.1h".
func Hours(h float64) string {
	// By whole seconds: the same time added up in other steps reads the same.
	seconds := int(math.Round(h * 3600))
	tenths := (seconds + 180) / 360
	switch {
	case seconds <= 0:
		return "0h"
	case tenths == 0:
		return "<0.1h"
	case tenths < 10000:
		return fmt.Sprintf("%d.%dh", tenths/10, tenths%10)
	}
	return fmt.Sprintf("%d,%03d.%dh", tenths/10000, tenths/10%1000, tenths%10)
}
