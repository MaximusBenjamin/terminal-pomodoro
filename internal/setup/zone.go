package setup

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ComputerZone is the time zone this computer is in: its name, or else, from
// the clock, a fixed offset (fromClock). "" when the offset is not a whole
// hour. A variable, so that tests can be on another computer.
var ComputerZone = func() (tz string, fromClock bool) {
	_, offset := time.Now().Zone()
	return computerZone(DetectTimezone(), offset)
}

// computerZone is ComputerZone for a detected name and the clock's offset
// from UTC in seconds.
func computerZone(name string, offset int) (string, bool) {
	switch {
	case name != "":
		return name, false
	case offset%3600 != 0:
		return "", false
	}
	return offsetZone(offset / 3600), true
}

// offsetZone is the zone that is always hours ahead of UTC. The Etc/GMT names
// have the sign the other way round: UTC+1 is Etc/GMT-1.
func offsetZone(hours int) string {
	if hours == 0 {
		return "UTC"
	}
	return fmt.Sprintf("Etc/GMT%+d", -hours)
}

// zoneFromFiles is the system's zone on macOS, Linux and the like: the name in
// the /etc/localtime link, or else the one written in /etc/timezone.
func zoneFromFiles(localtime, timezone string) string {
	if target, err := os.Readlink(localtime); err == nil {
		if tz := zoneFromPath(target); tz != "" {
			return tz
		}
	}
	b, err := os.ReadFile(timezone)
	name := strings.TrimSpace(string(b))
	if err != nil || name == "" || name == "Local" {
		return ""
	}
	if _, err := time.LoadLocation(name); err != nil {
		return ""
	}
	return name
}

var (
	offsetText = regexp.MustCompile(`^(?:gmt|utc|ut)?([+-])(\d{1,2})(?::?(\d\d))?$`)
	etcText    = regexp.MustCompile(`^etc/gmt([+-])(\d{1,2})$`)
)

// zoneKey makes two ways of writing a name alike: case, spacing, punctuation
// and accents do not count.
var zoneKey = strings.NewReplacer(" ", "", "\t", "", "_", "", "-", "", ".", "", "'", "", "’", "", "&", "and",
	"å", "a", "ã", "a", "á", "a", "ç", "c", "é", "e", "í", "i", "ô", "o", "ó", "o", "ü", "u").Replace

func key(s string) string { return zoneKey(strings.ToLower(s)) }

// otherWords are what people write that is not a zone's or a country's name in
// the tz database: the value is a zone, or a country in one of the two maps.
var otherWords = map[string]string{
	"uk": "United Kingdom", "great britain": "United Kingdom", "britain": "United Kingdom",
	"gb": "United Kingdom", "england": "United Kingdom", "scotland": "United Kingdom",
	"wales": "United Kingdom", "northern ireland": "United Kingdom",
	"usa": "United States", "us": "United States", "america": "United States",
	"united states of america": "United States",
	"holland":                  "Netherlands", "the netherlands": "Netherlands", "korea": "South Korea",
	"czechia": "Czech Republic", "uae": "United Arab Emirates", "turkiye": "Turkey",
	"burma": "Myanmar", "swaziland": "Eswatini", "ivory coast": "Côte d’Ivoire",

	"beijing": "Asia/Shanghai", "delhi": "Asia/Kolkata", "new delhi": "Asia/Kolkata",
	"mumbai": "Asia/Kolkata", "bombay": "Asia/Kolkata", "bangalore": "Asia/Kolkata",
	"bengaluru": "Asia/Kolkata", "chennai": "Asia/Kolkata", "hanoi": "Asia/Ho_Chi_Minh",
	"saigon": "Asia/Ho_Chi_Minh", "osaka": "Asia/Tokyo", "abu dhabi": "Asia/Dubai",
	"cape town": "Africa/Johannesburg", "geneva": "Europe/Zurich", "munich": "Europe/Berlin",
	"hamburg": "Europe/Berlin", "frankfurt": "Europe/Berlin", "rotterdam": "Europe/Amsterdam",
	"the hague": "Europe/Amsterdam", "utrecht": "Europe/Amsterdam", "eindhoven": "Europe/Amsterdam",
	"barcelona": "Europe/Madrid", "milan": "Europe/Rome", "manchester": "Europe/London",
	"edinburgh": "Europe/London", "st petersburg": "Europe/Moscow", "tel aviv": "Asia/Jerusalem",
	"washington": "America/New_York", "boston": "America/New_York", "miami": "America/New_York",
	"atlanta": "America/New_York", "philadelphia": "America/New_York",
	"houston": "America/Chicago", "dallas": "America/Chicago", "austin": "America/Chicago",
	"san francisco": "America/Los_Angeles", "seattle": "America/Los_Angeles",
	"san diego": "America/Los_Angeles", "las vegas": "America/Los_Angeles",
	"montreal": "America/Toronto", "ottawa": "America/Toronto", "calgary": "America/Edmonton",
	"canberra": "Australia/Sydney", "rio de janeiro": "America/Sao_Paulo", "rio": "America/Sao_Paulo",
}

// ParseZone reads a time zone as people write one: a zone's name, a city, a
// country with one clock, GMT+1 or UTC-5, or "auto" for this computer's. The
// error says what to type instead.
func ParseZone(s string) (string, error) {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	if low == "auto" {
		if tz, _ := ComputerZone(); tz != "" {
			return tz, nil
		}
		return "", errors.New("This computer's time zone cannot be read: type a city, such as london or new york.")
	}
	tz, err := findZone(low)
	if err != nil {
		return "", err
	}
	if tz != "" {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz, nil
		}
	}
	return "", errors.New("Not a time zone tpom knows: type a city (london, new york), a country (uk) or GMT+1.")
}

// findZone is ParseZone for lower case text: "" when it is not known.
func findZone(low string) (string, error) {
	compact := strings.ReplaceAll(strings.ReplaceAll(low, " ", ""), "−", "-")
	if compact == "gmt" || compact == "utc" {
		return "UTC", nil
	}
	if m := etcText.FindStringSubmatch(compact); m != nil {
		// The database's own name, with its own sign.
		n, _ := strconv.Atoi(m[1] + m[2])
		return offsetIn(-n)
	}
	if m := offsetText.FindStringSubmatch(compact); m != nil {
		if m[3] != "" && m[3] != "00" {
			return "", errors.New("Only whole hours work as an offset: type a city instead, such as kolkata.")
		}
		n, _ := strconv.Atoi(m[1] + m[2])
		return offsetIn(n)
	}

	want := key(low)
	if want == "" {
		return "", nil
	}
	for word, means := range otherWords {
		if key(word) == want {
			if strings.Contains(means, "/") {
				return means, nil
			}
			want = key(means)
			break
		}
	}
	for country, tz := range countryZones {
		if key(country) == want {
			return tz, nil
		}
	}
	for country, cities := range severalZones {
		if key(country) == want {
			return "", fmt.Errorf("%s has more than one time zone: type a city, such as %s.", country, cities)
		}
	}
	cities, others := strings.Fields(cityZones), strings.Fields(otherZones)
	all := slices.Concat(cities, others)
	// A full name first, then a city, then a short name such as CET.
	for _, tz := range all {
		if strings.Contains(tz, "/") && key(tz) == want {
			return tz, nil
		}
	}
	for _, tz := range cities {
		if key(tz[strings.LastIndex(tz, "/")+1:]) == want {
			return tz, nil
		}
	}
	for _, tz := range others {
		if key(tz) == want {
			return tz, nil
		}
	}
	return "", nil
}

// offsetIn is offsetZone for hours that exist.
func offsetIn(hours int) (string, error) {
	if hours < -12 || hours > 14 {
		return "", errors.New("Offsets run from UTC-12 to UTC+14.")
	}
	return offsetZone(hours), nil
}

// ZoneLabel is how a zone is shown: a fixed offset as UTC+1, not Etc/GMT-1.
func ZoneLabel(tz string) string {
	if m := etcText.FindStringSubmatch(strings.ToLower(tz)); m != nil {
		n, _ := strconv.Atoi(m[1] + m[2])
		return fmt.Sprintf("UTC%+d", -n)
	}
	return tz
}

// fixedZone reports that a zone's clock never changes for summer.
func fixedZone(tz string) bool {
	if strings.HasPrefix(tz, "Etc/") {
		return true
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || strings.Contains(tz, "/") {
		return false
	}
	_, january := time.Date(2027, time.January, 15, 12, 0, 0, 0, loc).Zone()
	_, july := time.Date(2027, time.July, 15, 12, 0, 0, 0, loc).Zone()
	return january == july
}

// ZoneUnderstood says which zone was taken for what was typed.
func ZoneUnderstood(tz string) string {
	text := "Time zone: " + ZoneLabel(tz) + "."
	if fixedZone(tz) {
		text += " A fixed offset has no summer time."
	}
	return text
}

// ZoneTaken says which zone a sign-up took without asking, and where to
// change it.
func ZoneTaken(tz string, fromClock bool) string {
	from := ", from this computer."
	if fromClock {
		from = " (no summer time), from this computer's clock."
	}
	return "Time zone: " + ZoneLabel(tz) + from + " Change it in Settings."
}
