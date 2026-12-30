package setup

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestParseZone(t *testing.T) {
	onComputer(t, "Asia/Tokyo", false)
	for in, want := range map[string]string{
		"Europe/Amsterdam": "Europe/Amsterdam", "europe / AMSTERDAM": "Europe/Amsterdam",
		"america/new york": "America/New_York", "New York": "America/New_York", "newyork": "America/New_York",
		"london": "Europe/London", "  London  ": "Europe/London", "port au prince": "America/Port-au-Prince",
		"st. john's": "America/St_Johns", "São Paulo": "America/Sao_Paulo", "buenos aires": "America/Argentina/Buenos_Aires",
		"UK": "Europe/London", "United Kingdom": "Europe/London", "england": "Europe/London",
		"Netherlands": "Europe/Amsterdam", "germany": "Europe/Berlin", "japan": "Asia/Tokyo", "India": "Asia/Kolkata",
		"south korea": "Asia/Seoul", "Trinidad and Tobago": "America/Port_of_Spain", "ivory coast": "Africa/Abidjan",
		"beijing": "Asia/Shanghai", "San Francisco": "America/Los_Angeles", "US/Pacific": "US/Pacific",
		"asia/calcutta": "Asia/Calcutta", "cet": "CET",
		// The offset as people write it; the zone's name has the other sign.
		"GMT+1": "Etc/GMT-1", "UTC+1": "Etc/GMT-1", "gmt + 1": "Etc/GMT-1", "+1": "Etc/GMT-1", "utc+01:00": "Etc/GMT-1",
		"UTC-5": "Etc/GMT+5", "gmt −5": "Etc/GMT+5", "utc+14": "Etc/GMT-14", "utc-12": "Etc/GMT+12",
		"gmt": "UTC", "utc": "UTC", "UTC+0": "UTC",
		// The database's own name keeps its own sign.
		"Etc/GMT-1": "Etc/GMT-1", "etc/gmt+5": "Etc/GMT+5",
		"auto": "Asia/Tokyo", "AUTO": "Asia/Tokyo",
	} {
		if got, err := ParseZone(in); err != nil || got != want {
			t.Errorf("ParseZone(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"": "Not a time zone", "nowhere": "Not a time zone", "Local": "Not a time zone", "Factory": "Not a time zone",
		"/etc/localtime": "Not a time zone", "../Europe/London": "Not a time zone", "12": "Not a time zone",
		"USA":           "United States has more than one time zone: type a city, such as new york,",
		"united states": "more than one", "Australia": "such as sydney", "canada": "such as halifax",
		"gmt+5:30": "Only whole hours", "utc+545": "Only whole hours",
		"gmt+15": "UTC-12 to UTC+14", "utc-13": "UTC-12 to UTC+14", "Etc/GMT+13": "UTC-12 to UTC+14",
	} {
		if got, err := ParseZone(in); err == nil || got != "" || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseZone(%q) = %q, %v; want an error with %q", in, got, err, want)
		}
	}
}

// The sign, against the clock itself: every offset read, shown and read again
// is that many hours ahead of UTC.
func TestOffsetsKeepTheirSign(t *testing.T) {
	noon := time.Date(2026, time.June, 30, 12, 0, 0, 0, time.UTC)
	for hours := -12; hours <= 14; hours++ {
		tz := offsetZone(hours)
		loc, err := time.LoadLocation(tz)
		if err != nil {
			t.Fatal(err)
		}
		if _, off := noon.In(loc).Zone(); off != hours*3600 {
			t.Errorf("%d hours is %s, which is %d seconds", hours, tz, off)
		}
		for _, text := range []string{ZoneLabel(tz), strings.Replace(ZoneLabel(tz), "UTC", "gmt ", 1), tz} {
			if got, err := ParseZone(text); err != nil || got != tz {
				t.Errorf("ParseZone(%q) = %q, %v; want %q", text, got, err, tz)
			}
		}
		if got, clock := computerZone("", hours*3600); got != tz || !clock {
			t.Errorf("clock at %d hours: %q, %v", hours, got, clock)
		}
	}
}

func TestComputerZone(t *testing.T) {
	for _, c := range []struct {
		name      string
		offset    int
		want      string
		fromClock bool
	}{
		{"Europe/Amsterdam", 3600, "Europe/Amsterdam", false},
		{"Asia/Kolkata", 19800, "Asia/Kolkata", false},
		{"", 3600, "Etc/GMT-1", true},
		{"", -5 * 3600, "Etc/GMT+5", true},
		{"", 0, "UTC", true},
		{"", 19800, "", false}, // not a whole hour: ask
		{"", -34200, "", false},
	} {
		if got, clock := computerZone(c.name, c.offset); got != c.want || clock != c.fromClock {
			t.Errorf("computerZone(%q, %d) = %q, %v", c.name, c.offset, got, clock)
		}
	}
	t.Setenv("TZ", "Asia/Tokyo")
	if got, clock := ComputerZone(); got != "Asia/Tokyo" || clock {
		t.Errorf("ComputerZone() = %q, %v", got, clock)
	}
	// Names the server refuses are not taken from TZ.
	for _, tz := range []string{"posixrules", "localtime"} {
		t.Setenv("TZ", tz)
		if got := DetectTimezone(); got == tz {
			t.Errorf("TZ=%s gave %q", tz, got)
		}
	}
}

// scribble writes a name the way somebody might: any case, any spacing.
func scribble(s string) string {
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", rand.IntN(3)))
	for _, r := range s {
		c := string(r)
		if c == "_" || c == " " {
			c = []string{" ", "  ", "_", "", "-"}[rand.IntN(5)]
		} else if rand.IntN(2) == 0 {
			c = strings.ToUpper(c)
		} else {
			c = strings.ToLower(c)
		}
		b.WriteString(c)
	}
	b.WriteString(strings.Repeat(" ", rand.IntN(3)))
	return b.String()
}

// Everything in the tables is understood however it is cased and spaced, and
// gives a zone that exists.
func TestEveryNameInTheTablesIsUnderstood(t *testing.T) {
	read := func(typed, want string) {
		if got, err := ParseZone(typed); err != nil || got != want {
			t.Errorf("ParseZone(%q) = %q, %v; want %q", typed, got, err, want)
		}
	}
	for range 3 {
		for _, tz := range strings.Fields(cityZones) {
			read(scribble(tz), tz)
			city := tz[strings.LastIndex(tz, "/")+1:]
			got, err := ParseZone(scribble(city))
			// A country of the same name goes first (Mexico City is not one).
			if _, country := countryZones[city]; !country && (err != nil || got != tz) {
				t.Errorf("city %q = %q, %v; want %q", city, got, err, tz)
			}
		}
		for country, tz := range countryZones {
			read(scribble(country), tz)
		}
		for word, means := range otherWords {
			want := means
			if !strings.Contains(means, "/") {
				var several error
				want, several = ParseZone(means)
				if several != nil {
					if _, err := ParseZone(scribble(word)); err == nil || err.Error() != several.Error() {
						t.Errorf("%q: %v, want %v", word, err, several)
					}
					continue
				}
			}
			read(scribble(word), want)
		}
	}
	// The cities the messages name can be typed.
	for country, cities := range severalZones {
		for _, city := range strings.Split(strings.ReplaceAll(cities, " or ", ", "), ", ") {
			if _, err := ParseZone(city); err != nil {
				t.Errorf("%s offers %q: %v", country, city, err)
			}
		}
	}
}
