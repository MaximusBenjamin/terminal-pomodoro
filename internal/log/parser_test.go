package log

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

var testHabits = []common.Habit{
	{ID: 1, Name: "programming", Color: "#7aa2f7"},
	{ID: 2, Name: "mathematics", Color: "#bb9af7"},
	{ID: 3, Name: "finance", Color: "#9ece6a"},
	{ID: 4, Name: "japanese", Color: "#e0af68"},
}

// The fixed times of cases B2 (Wednesday, 3 pm) and B3 (half past one at night).
var (
	b2Now = time.Date(2026, 12, 23, 15, 0, 0, 0, time.Local)
	b3Now = time.Date(2026, 12, 23, 1, 30, 0, 0, time.Local)
)

func TestParseDuration(t *testing.T) {
	tests := []struct {
		input    string
		wantSecs int
		wantErr  bool
	}{
		{"30m math", 30 * 60, false},
		{"2h programming", 2 * 3600, false},
		{"1.5h finance", 90 * 60, false},
		{"1h 30m math", 90 * 60, false},
		{"1h30m math", 90 * 60, false},
		{"2h15m programming", 0, true}, // over 2 hours
		{"1h30 math", 90 * 60, false},
		{"1h 30 min math", 90 * 60, false},
		{"math 1h30m yesterday", 90 * 60, false},
		{"2h 15 march math", 2 * 3600, false},
		{"45 minutes finance", 45 * 60, false},
		{"2 hours programming", 2 * 3600, false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result, err := parseSession(tt.input, testHabits, b2Now)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.DurationSecs != tt.wantSecs {
				t.Errorf("duration = %d, want %d", result.DurationSecs, tt.wantSecs)
			}
		})
	}
}

func TestParseTimeRange(t *testing.T) {
	tests := []struct {
		input    string
		wantSecs int
		wantErr  bool
	}{
		{"1pm to 2pm programming", 3600, false},
		{"1:30pm - 2:30pm math", 3600, false},
		{"9am to 11am programming", 2 * 3600, false},
		{"13:00 to 14:00 finance", 3600, false},
		{"11:36pm to 0:09am math", 33 * 60, false}, // crosses midnight
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			now := b2Now
			if tt.input == "11:36pm to 0:09am math" {
				now = b3Now // the evening before is over only after midnight
			}
			result, err := parseSession(tt.input, testHabits, now)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.DurationSecs != tt.wantSecs {
				t.Errorf("duration = %d, want %d", result.DurationSecs, tt.wantSecs)
			}
		})
	}
}

func TestParseHabitMatching(t *testing.T) {
	tests := []struct {
		input     string
		wantHabit string
		wantErr   bool
	}{
		{"30m programming", "programming", false},
		{"30m math", "mathematics", false},   // prefix match
		{"30m prog", "programming", false},   // prefix match
		{"30m fin", "finance", false},         // prefix match
		{"30m jap", "japanese", false},        // prefix match
		{"30m nonexistent", "", true},         // no match
		{"30m", "", true},                     // no habit
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result, err := ParseSessionInput(tt.input, testHabits)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.HabitName != tt.wantHabit {
				t.Errorf("habit = %q, want %q", result.HabitName, tt.wantHabit)
			}
		})
	}
}

func TestParseEmpty(t *testing.T) {
	_, err := ParseSessionInput("", testHabits)
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestParseInvalidFormat(t *testing.T) {
	_, err := ParseSessionInput("just some words", testHabits)
	if err == nil {
		t.Fatal("expected error for unparseable input")
	}
}

func TestMatchHabit(t *testing.T) {
	tests := []struct {
		name    string
		want    string
		wantErr bool
	}{
		{"programming", "programming", false},
		{"PROGRAMMING", "programming", false}, // case insensitive
		{"math", "mathematics", false},         // prefix
		{"", "", true},                          // empty
		{"xyz", "", true},                       // no match
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, err := matchHabit(tt.name, testHabits)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if h.Name != tt.want {
				t.Errorf("got %q, want %q", h.Name, tt.want)
			}
		})
	}
}

func TestParseTimeOfDay(t *testing.T) {
	tests := []struct {
		input    string
		wantHour int
		wantMin  int
		wantErr  bool
	}{
		{"1pm", 13, 0, false},
		{"1:30pm", 13, 30, false},
		{"1:30 pm", 13, 30, false},
		{"12am", 0, 0, false},
		{"12pm", 12, 0, false},
		{"13:00", 13, 0, false},
		{"9am", 9, 0, false},
		{"abc", 0, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			pt, err := parseTimeOfDay(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if pt.hour != tt.wantHour || pt.min != tt.wantMin {
				t.Errorf("got %d:%02d, want %d:%02d", pt.hour, pt.min, tt.wantHour, tt.wantMin)
			}
		})
	}
}

func TestResolveDate(t *testing.T) {
	now := b2Now
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	tests := []struct {
		input string
		want  time.Time
	}{
		{"", today},
		{"today", today},
		{"yesterday", today.AddDate(0, 0, -1)},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := resolveDate(tt.input, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	// Weekday resolves to the most recent occurrence (not today)
	monday, err := resolveDate("monday", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if monday.Weekday() != time.Monday {
		t.Errorf("monday resolved to %v", monday.Weekday())
	}
	if !monday.Before(today) {
		t.Error("monday should be before today (resolves to past week)")
	}
}

func TestParseDateModifiers(t *testing.T) {
	// "30m math yesterday" should produce a session on yesterday's date
	result, err := ParseSessionInput("30m math yesterday", testHabits)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	now := time.Now().Local()
	yesterday := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location())
	if result.StartTime.Year() != yesterday.Year() || result.StartTime.Month() != yesterday.Month() || result.StartTime.Day() != yesterday.Day() {
		t.Errorf("expected yesterday's date, got %v", result.StartTime)
	}
}

func localTime(y int, m time.Month, d, hour, minute int) time.Time {
	return time.Date(y, m, d, hour, minute, 0, 0, time.Local)
}

// B2: the text is either fully understood or refused.
func TestB2HandLogging(t *testing.T) {
	read := []struct {
		input string
		secs  int
		start time.Time
	}{
		{"1,5h math", 90 * 60, localTime(2026, 12, 23, 13, 30)},
		{"30m math 25 march 2025", 30 * 60, localTime(2025, 3, 25, 11, 30)},
		{"30m math march 25th, 2025", 30 * 60, localTime(2025, 3, 25, 11, 30)},
		{"42s math", 42, b2Now.Add(-42 * time.Second)},
		{"42 sec math", 42, b2Now.Add(-42 * time.Second)},
		{"42 seconds math", 42, b2Now.Add(-42 * time.Second)},
		{"math, 30m, at 9 am on 1st april", 30 * 60, localTime(2026, 4, 1, 9, 0)},
		{"30m math 2.3.2026", 30 * 60, localTime(2026, 3, 2, 11, 30)},
		{"3:05pm to 3:05pm math yesterday", 0, time.Time{}}, // a whole day
		{"1.50h math", 90 * 60, localTime(2026, 12, 23, 13, 30)},
		{"1:30-2:30pm math", 3600, localTime(2026, 12, 23, 13, 30)},
		{"1-2pm math", 3600, localTime(2026, 12, 23, 13, 0)},
		{"7 to 9pm math yesterday", 2 * 3600, localTime(2026, 12, 22, 19, 0)},
		{"8pm to 10 math yesterday", 2 * 3600, localTime(2026, 12, 22, 20, 0)},
		{"11 to 1pm math", 2 * 3600, localTime(2026, 12, 23, 11, 0)},
		{"13 to 14 math", 3600, localTime(2026, 12, 23, 13, 0)},
		{"9:00 to 10:30 math", 90 * 60, localTime(2026, 12, 23, 9, 0)},
		{"2h math yesterday", 2 * 3600, localTime(2026, 12, 22, 10, 0)},
		{"22:00 to 0:00 math yesterday", 2 * 3600, localTime(2026, 12, 22, 22, 0)},
	}
	for _, tt := range read {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseSession(tt.input, testHabits, b2Now)
			if tt.secs == 0 {
				if err == nil {
					t.Fatalf("read as %ds from %v, want refused", got.DurationSecs, got.StartTime)
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got.DurationSecs != tt.secs || !got.StartTime.Equal(tt.start) ||
				got.HabitName != "mathematics" ||
				!got.EndTime.Equal(got.StartTime.Add(time.Duration(tt.secs)*time.Second)) {
				t.Errorf("read %s, %ds from %v to %v; want %ds from %v",
					got.HabitName, got.DurationSecs, got.StartTime, got.EndTime, tt.secs, tt.start)
			}
		})
	}

	unknown := func(words string) string {
		return fmt.Sprintf("I don't understand \"%s\". Nothing was saved.", words)
	}
	const (
		hint      = `I don't understand "30". Write 1h30 or 1h 30m.`
		shortYear = "Write the year in full, like 5/12/2025."
		length    = "A session lasts 1 second to 2 hours. Enter longer study as separate sessions."
		future    = "That ends in the future."
		tooOld    = "Sessions start in 2020 at the earliest."
		unparsed  = `could not parse. Examples: "30m math", "1pm to 2pm programming", "1:30pm-2:30pm math yesterday"`
		available = "Available: programming, mathematics, finance, japanese"
		whichHalf = "Morning or evening? Write am or pm, or 13:00."
	)
	refused := []struct{ input, want string }{
		{"-30m math", unknown("-30m")},
		{"- 2h math", unknown("-")},
		{"1h 30 math", hint},
		{"30m math tomorrow", unknown("tomorrow")},
		{"30m math last week", unknown("last week")},
		{"30m math 3 days ago", unknown("3 days ago")},
		{"30m math the day before yesterday", unknown("the day before")},
		{"30m math 1/12/25", shortYear},
		{"30m math 5/12/25", shortYear},
		{"30m math 31/02/2026", "31/02/2026 is not a date."},
		{"30m math 12/25/2026", "12/25/2026 is not a date."},
		{"30m math 45/13/2026", "45/13/2026 is not a date."},
		{"30m math 31 april", "31 april is not a date."},
		{"30m math march", "Which day in march?"},
		{"30m math homework", unknown("homework")},
		{"30m 20m math", unknown("20m")},
		{"1pm to 2pm 30m math", unknown("30m")},
		{"1pm to 2pm 3pm math", unknown("3pm")},
		{"30m math today yesterday", unknown("yesterday")},
		{"1m 30s math", unknown("30s")},
		{"1 to 2 math", whichHalf},
		{"9 to 11 math", whichHalf},
		{"10 to 2 math yesterday", whichHalf},
		{"10:00 to 2:00 math yesterday", whichHalf},
		{"1.30h math", unknown("1.30h")},
		{"1,30h math", unknown("1.30h")},
		{"1,000m math", unknown("1.000m")},
		{"17h math", length},
		{"2h1m math", length},
		{"2,25h math", length},
		{"16h math yesterday", length},
		{"5 to 3pm math", length},
		{"9 to 5pm math yesterday", length},
		{"22:00 to 6:00 math yesterday", length},
		{"0m math", length},
		{"99999999999999999999999h math", length},
		{"9am to 3am math", length},
		{"4pm to 5pm math", future},
		{"30m math 4pm", future},
		{"30m math 24 december", future},
		{"30m math 31/12/2019", tooOld},
		{"1pm math", unparsed},
		{"math", unparsed},
		{"just some words", unparsed},
		{"30m", "no habit specified. " + available},
		{"30m nonexistent", `no habit "nonexistent". ` + available},
		// Order: subject, date, unknown words, limits.
		{"30m xyz 31/02/2026", `no habit "xyz". ` + available},
		{"30m math 31/02/2026 homework", "31/02/2026 is not a date."},
		{"30m math today 31/02/2026", "31/02/2026 is not a date."},
		{"17h math homework", unknown("homework")},
	}
	for _, tt := range refused {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseSession(tt.input, testHabits, b2Now)
			if err == nil {
				t.Fatalf("read as %ds from %v, want %q", got.DurationSecs, got.StartTime, tt.want)
			}
			if err.Error() != tt.want {
				t.Errorf("error %q, want %q", err, tt.want)
			}
		})
	}
}

// typed is a hand-logged text built from valid parts, and what it says.
type typed struct {
	parts []string
	want  ParsedSession
}

func randomTyped(r *rand.Rand) typed {
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	today := localTime(2026, 12, 23, 0, 0)
	// clockText writes a time on a 24-hour clock or with am or pm.
	clockText := func(hour, minute int, twelve bool) string {
		h12, half := (hour+11)%12+1, "am"
		if hour >= 12 {
			half = "pm"
		}
		if !twelve {
			return fmt.Sprintf("%02d:%02d", hour, minute)
		}
		forms := []string{
			fmt.Sprintf("%d:%02d%s", h12, minute, half),
			fmt.Sprintf("%d:%02d %s", h12, minute, strings.ToUpper(half)),
		}
		if minute == 0 {
			forms = append(forms, fmt.Sprintf("%d%s", h12, half), fmt.Sprintf("%d %s", h12, half))
		}
		return pick(forms...)
	}

	// Clocks going forward skip some times; those are not valid parts.
	exists := func(t time.Time, hour, minute int) bool { return t.Hour() == hour && t.Minute() == minute }
	for {
		var day time.Time
		switch r.IntN(4) {
		case 0:
			day = today
		case 1:
			day = today.AddDate(0, 0, -1-r.IntN(7))
		case 2:
			day = localTime(2026, 1, 1, 0, 0).AddDate(0, 0, r.IntN(356))
		default:
			day = localTime(2020, 1, 2, 0, 0).AddDate(0, 0, r.IntN(2500))
		}

		// The date, or none for today.
		y, m, d := day.Year(), day.Month(), day.Day()
		month := pick(strings.ToLower(m.String()), m.String()[:3])
		nth := fmt.Sprintf("%d%s", d, pick("", "st", "nd", "rd", "th"))
		dates := []string{
			fmt.Sprintf("%d/%d/%d", d, m, y), fmt.Sprintf("%02d-%02d-%d", d, m, y),
			fmt.Sprintf("%d.%d.%d", d, m, y), day.Format("2006-01-02"),
			fmt.Sprintf("%s %s %d", nth, month, y), fmt.Sprintf("%s %s %d", month, nth, y),
		}
		if y == today.Year() {
			dates = append(dates, fmt.Sprintf("%d/%d", d, m), fmt.Sprintf("%d-%d", d, m),
				nth+" "+month, month+" "+nth)
		}
		if ago := int(today.Sub(day).Round(24*time.Hour) / (24 * time.Hour)); ago == 0 {
			dates = append(dates, "today", "", "", "")
		} else if ago >= 1 && ago <= 7 {
			name := strings.ToLower(day.Weekday().String())
			dates = append(dates, pick(name, name[:3]))
			if ago == 1 {
				dates = append(dates, "yesterday")
			}
		}
		date := pick(dates...)

		var parts []string
		var secs int
		var start, end time.Time
		if r.IntN(4) == 0 { // a time range
			fh, fm := r.IntN(24), r.IntN(4)*15
			minutes := 15 * (1 + r.IntN(10))
			until := (fh*60 + fm + minutes) % (24 * 60)
			// Mixed styles are read differently: see TestB2HourPairs.
			twelve := r.IntN(4) != 0
			from, to := clockText(fh, fm, twelve), clockText(until/60, until%60, twelve)
			start = localTime(y, m, d, fh, fm)
			end = localTime(y, m, d, until/60, until%60)
			if until <= fh*60+fm {
				end = localTime(y, m, d+1, until/60, until%60)
			}
			if !exists(start, fh, fm) || !exists(end, until/60, until%60) {
				continue
			}
			secs = int(end.Sub(start) / time.Second)
			parts = append(parts, from+pick(" to ", " - ", "-", " til ", " until ", " – ")+to)
		} else {
			var length string
			switch r.IntN(5) {
			case 0:
				n := 1 + r.IntN(150)
				secs, length = n*60, fmt.Sprintf("%d%s", n, pick("m", " m", "min", " mins", " minutes", "M"))
			case 1:
				n := 1 + r.IntN(3)
				secs, length = n*3600, fmt.Sprintf("%d%s", n, pick("h", " h", "hr", " hrs", " hours"))
			case 2:
				n := 1 + r.IntN(10) // quarter hours
				dec := fmt.Sprintf("%d%s", n/4, []string{".0", ".25", ".5", ".75"}[n%4])
				secs, length = n*900, strings.Replace(dec, ".", pick(".", ","), 1)+"h"
			case 3:
				h, mins := 1+r.IntN(2), r.IntN(60)
				secs = h*3600 + mins*60
				length = fmt.Sprintf(pick("%dh%02d", "%dh%02dm", "%dh %02dm", "%dh %02d min", "%d hours %d minutes"), h, mins)
			default:
				n := 1 + r.IntN(maxSessionSecs)
				secs, length = n, fmt.Sprintf("%d%s", n, pick("s", " sec", " seconds"))
			}
			parts = append(parts, length)
			dur := time.Duration(secs) * time.Second
			if r.IntN(2) == 0 {
				h, mins := r.IntN(24), r.IntN(60)
				parts = append(parts, clockText(h, mins, r.IntN(4) != 0))
				start = localTime(y, m, d, h, mins)
				if !exists(start, h, mins) {
					continue
				}
				end = start.Add(dur)
			} else {
				end = b2Now
				if !day.Equal(today) {
					end = localTime(y, m, d, 12, 0)
				}
				start = end.Add(-dur)
			}
		}
		if end.After(b2Now) {
			continue // that would be refused: build another
		}

		habit := testHabits[r.IntN(len(testHabits))]
		name := pick(habit.Name, []string{"prog", "math", "fin", "jap"}[habit.ID-1])
		parts = append(parts, pick(name, strings.ToUpper(name)))
		if date != "" {
			parts = append(parts, date)
		}
		for range r.IntN(3) {
			parts = append(parts, pick("from", "at", "on", "At"))
		}
		r.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
		return typed{parts, ParsedSession{DurationSecs: secs, HabitID: habit.ID,
			HabitName: habit.Name, StartTime: start, EndTime: end}}
	}
}

func (in typed) text(r *rand.Rand) string {
	s := in.parts[0]
	for _, p := range in.parts[1:] {
		s += []string{" ", " ", "  ", ", "}[r.IntN(4)] + p
	}
	return s
}

// B2, generated: texts built from valid parts in any order are read as built;
// with one unknown word or number put in anywhere they are refused.
func TestB2Generated(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 2))
	extra := []string{"homework", "tomorrow", "xyz", "last", "week", "ago", "the", "for",
		"3", "7", "30", "99", "-", "noon"}

	failed := 0
	for range 20000 {
		in := randomTyped(r)
		text := in.text(r)
		got, err := parseSession(text, testHabits, b2Now)
		w := in.want
		if w.DurationSecs > maxSessionSecs {
			if err != errLength {
				t.Errorf("%q: %ds (err %v), want it refused as too long", text, got.DurationSecs, err)
				failed++
			}
		} else if err != nil || got.HabitID != w.HabitID || got.DurationSecs != w.DurationSecs ||
			!got.StartTime.Equal(w.StartTime) || !got.EndTime.Equal(w.EndTime) {
			t.Errorf("%q: got habit %d, %ds, %v (err %v); want habit %d, %ds, %v", text,
				got.HabitID, got.DurationSecs, got.StartTime, err, w.HabitID, w.DurationSecs, w.StartTime)
			failed++
		}

		words := strings.Fields(text)
		at := r.IntN(len(words) + 1)
		word := extra[r.IntN(len(extra))]
		words = append(words[:at], append([]string{word}, words[at:]...)...)
		bad := strings.Join(words, " ")
		if got, err := parseSession(bad, testHabits, b2Now); err == nil {
			t.Errorf("%q: read as habit %d, %ds, %v; want refused", bad,
				got.HabitID, got.DurationSecs, got.StartTime)
			failed++
		}
		if failed >= 10 {
			t.Fatal("stopping after 10 failures")
		}
	}
}

// B2, all pairs of whole hours: with am or pm on one side the shorter session,
// without either a 24-hour clock or a refusal.
func TestB2HourPairs(t *testing.T) {
	read := func(text string) (ParsedSession, error) { return parseSession(text, testHabits, b2Now) }
	for a := 1; a <= 12; a++ {
		for b := 1; b <= 12; b++ {
			shorter := ((b-a)*60 + 24*60) % (12 * 60)
			if shorter == 0 {
				shorter = 12 * 60
			}
			for _, half := range []string{"am", "pm"} {
				for _, text := range []string{
					fmt.Sprintf("%d to %d%s math yesterday", a, b, half),
					fmt.Sprintf("%d%s to %d math yesterday", a, half, b),
				} {
					got, err := read(text)
					switch {
					case shorter*60 > maxSessionSecs:
						if err != errLength {
							t.Errorf("%q: %ds (err %v), want it refused as too long", text, got.DurationSecs, err)
						}
					case err != nil || got.DurationSecs != shorter*60:
						t.Errorf("%q: %ds (err %v), want %ds", text, got.DurationSecs, err, shorter*60)
					}
				}
			}
		}
	}
	for a := 0; a < 24; a++ {
		for b := a + 1; b < 24; b++ {
			text := fmt.Sprintf("%d to %d math yesterday", a, b)
			got, err := read(text)
			switch {
			case a >= 1 && b <= 12:
				if err != errWhichHalf {
					t.Errorf("%q: %ds (err %v), want %v", text, got.DurationSecs, err, errWhichHalf)
				}
			case (b-a)*3600 > maxSessionSecs:
				if err != errLength {
					t.Errorf("%q: %ds (err %v), want it refused as too long", text, got.DurationSecs, err)
				}
			default:
				if err != nil || got.DurationSecs != (b-a)*3600 {
					t.Errorf("%q: %ds (err %v), want %ds", text, got.DurationSecs, err, (b-a)*3600)
				}
			}
		}
	}
}

// B3: just after midnight a time without a date means last evening.
func TestB3AfterMidnight(t *testing.T) {
	at := func(hour, minute int) time.Time { return localTime(2026, 12, 23, hour, minute) }
	const future = "That ends in the future."
	tests := []struct {
		now   time.Time
		input string
		start time.Time
		err   string
	}{
		{at(1, 30), "11pm to 1am math", localTime(2026, 12, 22, 23, 0), ""},
		{at(1, 30), "0:15 to 1:15 math", at(0, 15), ""},
		{at(1, 30), "1pm to 2pm math", localTime(2026, 12, 22, 13, 0), ""},
		{at(1, 30), "1h math 11pm", localTime(2026, 12, 22, 23, 0), ""},
		{at(1, 30), "11pm to 1am math today", time.Time{}, future},
		{at(1, 30), "1:00 to 1:33 math", at(1, 0), ""}, // within the 5 minutes
		{at(3, 59), "11pm to 1am math", localTime(2026, 12, 22, 23, 0), ""},
		{at(4, 0), "11pm to 1am math", time.Time{}, future},
	}
	for _, tt := range tests {
		t.Run(tt.now.Format("15:04 ")+tt.input, func(t *testing.T) {
			got, err := parseSession(tt.input, testHabits, tt.now)
			if tt.err != "" {
				if err == nil || err.Error() != tt.err {
					t.Fatalf("got start %v, err %v; want %q", got.StartTime, err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !got.StartTime.Equal(tt.start) {
				t.Errorf("start %v, want %v", got.StartTime, tt.start)
			}
		})
	}
}

// Names that are also a weekday, a month, a time or the start of one another.
var b4Habits = []common.Habit{
	{ID: 1, Name: "SAT"},
	{ID: 2, Name: "May"},
	{ID: 3, Name: "5 am club"},
	{ID: 4, Name: "Mathematics"},
	{ID: 5, Name: "Mathematics II"},
}

// B4: difficult subject names.
func TestB4DifficultNames(t *testing.T) {
	today := localTime(2026, 12, 23, 14, 30)
	saturday := localTime(2026, 12, 19, 11, 30)
	tests := []struct {
		input string
		id    int
		start time.Time
	}{
		{"30m sat", 1, today},
		{"30m may", 2, today},
		{"30m 5 am club", 3, today},
		{"30m sat sat", 1, saturday},
		{"30m mathematics sat", 4, saturday},
		{"30m may 3 may 2026", 2, localTime(2026, 5, 3, 11, 30)},
		{"30m mathematics ii", 5, today},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseSession(tt.input, b4Habits, b2Now)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got.HabitID != tt.id || got.DurationSecs != 30*60 || !got.StartTime.Equal(tt.start) {
				t.Errorf("got habit %d, %ds, %v; want habit %d, 1800s, %v",
					got.HabitID, got.DurationSecs, got.StartTime, tt.id, tt.start)
			}
		})
	}
}

func habitsNamed(names ...string) []common.Habit {
	habits := make([]common.Habit, len(names))
	for i, name := range names {
		habits[i] = common.Habit{ID: i + 1, Name: name}
	}
	return habits
}

// B4: a forgotten subject is refused, and two full names are not guessed between.
func TestB4ForgottenSubject(t *testing.T) {
	tests := []struct {
		input  string
		habits []common.Habit
		want   string // the error, "" when accepted
	}{
		{"30m at 1pm", habitsNamed("Atlas"), "no habit specified. Available: Atlas"},
		{"30m on monday", habitsNamed("Online course"), "no habit specified. Available: Online course"},
		{"1h 1:00 pm", habitsNamed("PMP exam"), "no habit specified. Available: PMP exam"},
		{"1h 1:00 pm", habitsNamed("PM"), "no habit specified. Available: PM"},
		{"1h30 min", habitsNamed("Mindfulness"), "no habit specified. Available: Mindfulness"},
		{"2h 30m", habitsNamed("2h study"), "no habit specified. Available: 2h study"},
		{"30m m", habitsNamed("Mathematics"), ""},
		{"2h SAT monday", habitsNamed("SAT", "Monday"), `Which subject: "SAT" or "Monday"?`},
		{"2h monday sat", habitsNamed("SAT", "Monday"), `Which subject: "Monday" or "SAT"?`},
	}
	for _, tt := range tests {
		t.Run(tt.input+" "+tt.habits[0].Name, func(t *testing.T) {
			got, err := parseSession(tt.input, tt.habits, b2Now)
			switch {
			case tt.want == "" && (err != nil || got.HabitID != 1):
				t.Errorf("got habit %d, err %v; want it accepted", got.HabitID, err)
			case tt.want != "" && (err == nil || err.Error() != tt.want):
				t.Errorf("got %s %ds, err %v; want %q", got.HabitName, got.DurationSecs, err, tt.want)
			}
		})
	}
}

// B4, generated: a text without a subject is never saved, whatever the subjects
// are called, unless it happens to contain one's full name.
func TestB4ForgottenSubjectGenerated(t *testing.T) {
	names := []string{
		"SAT", "May", "5 am club", "Math", "Math 1", "Math 2", "Math II", "Mathematics",
		"March madness", "Sunday school", "9-10", "1:1", "24/7", "CS50", "CS 50", "Physics 101",
		"100m sprint", "100m", "10k run", "2h study", "30 min abs", "PM", "PMP exam",
		"American history", "Atlas", "Online course", "On call", "From zero", "Topology", "Till",
		"Mindfulness", "Minutes", "Hour of code", "Seconds", "M", "H", "S", "3D", "7 habits",
		"Today", "Monday", "Mon projet", "Dec", "Second language", "2048", "30", "A, B", "1,5",
		"Class of 2025", "2025", "Level 3 may", "at", "to do", "12:30 lunch", "1pm nap", "1 may",
		"25 march", "2026-12-01", "-", "l'été", "數學", "🎹 piano", "Untitled", "  spaced   name",
		"math 3 may 2025", "yesterday once more", "m2", "h2o", "R", "1st year", "21st century",
	}
	lengths := []string{"30m", "45 min", "1h", "2h", "1h30", "1h 30m", "1.5h", "42 sec", "90 minutes"}
	starts := []string{"1pm", "1:00 pm", "9 am", "13:00", "10:30", "3:15am"}
	ranges := []string{"1pm to 2pm", "1:00 pm to 2:00 pm", "09:00-10:30", "9 am until 11 am", "13:00 till 14:00"}
	dates := []string{"today", "yesterday", "sat", "monday", "3 may", "may 3", "3 may 2025",
		"3/5/2026", "2026-05-03", "5/3", "1st march"}

	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 5))
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	failed := 0
	for range 20000 {
		var chosen []string
		for _, i := range r.Perm(len(names))[:1+r.IntN(6)] {
			chosen = append(chosen, names[i])
		}

		var parts []string
		if r.IntN(3) == 0 {
			parts = append(parts, pick(ranges))
		} else {
			parts = append(parts, pick(lengths))
			if r.IntN(2) == 0 {
				parts = append(parts, []string{"", "at "}[r.IntN(2)]+pick(starts))
			}
		}
		if r.IntN(2) == 0 {
			parts = append(parts, pick(dates))
		}
		r.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
		text := strings.Join(parts, " ")

		got, err := parseSession(text, habitsNamed(chosen...), b2Now)
		if err != nil {
			continue
		}
		if !strings.Contains(" "+strings.ToLower(text)+" ", " "+strings.ToLower(tidy(got.HabitName))+" ") {
			t.Errorf("%q with %q: saved on %q", text, chosen, got.HabitName)
			if failed++; failed >= 10 {
				t.Fatal("stopping after 10 failures")
			}
		}
	}
}

// B4, generated: the text for editing reads back as the same session. It holds
// whole minutes, so seconds are left to applyEdit.
func TestB4Generated(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 4))
	first := localTime(2020, 1, 2, 0, 0)
	span := int64(b2Now.Add(-17*time.Hour).Sub(first) / time.Second)

	for range 5000 {
		h := b4Habits[r.IntN(len(b4Habits))]
		at := first.Add(time.Duration(r.Int64N(span)) * time.Second)
		s := api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, StartTime: at,
			ActualSecs: 60 + r.IntN(maxSessionSecs-59)}
		// A wall time that occurs twice when clocks go back reads as one of them.
		s.StartTime = localTime(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute()).
			Add(time.Duration(at.Second()) * time.Second)

		text := editPrefill(s)
		got, err := parseSession(text, b4Habits, b2Now)
		if err != nil || got.HabitID != h.ID || got.DurationSecs != s.ActualSecs/60*60 ||
			!got.StartTime.Equal(s.StartTime.Truncate(time.Minute)) {
			t.Fatalf("%q: got habit %d, %ds, %v (err %v); want habit %d, %ds, %v", text,
				got.HabitID, got.DurationSecs, got.StartTime, err, h.ID, s.ActualSecs/60*60, s.StartTime)
		}
	}
}

// 24:00 ends a range at midnight, and is nothing anywhere else.
func TestMidnightEndsARange(t *testing.T) {
	now := time.Date(2026, 12, 26, 23, 0, 0, 0, time.Local)
	next := time.Date(2026, 12, 26, 1, 0, 0, 0, time.Local)
	for _, c := range []struct {
		input string
		now   time.Time
		secs  int // 0: refused
	}{
		{"math 22:00-24:00", next, 7200},
		{"math 10pm-24:00", next, 7200},
		{"math 10pm - 24:00", next, 7200},
		{"math 24:00", next, 0},
		{"math 1h 24:00", next, 0},
		{"math 24:00-01:00", next, 0},
		{"math 22:00-24:30", next, 0},
		{"math 22:00-24:00 today", now, 0}, // still to come
	} {
		got, err := parseSession(c.input, testHabits, c.now)
		switch {
		case c.secs == 0 && err == nil:
			t.Errorf("%q: accepted as %v to %v", c.input, got.StartTime, got.EndTime)
		case c.secs > 0 && err != nil:
			t.Errorf("%q: %v", c.input, err)
		case c.secs > 0 && (got.DurationSecs != c.secs || !got.EndTime.Equal(time.Date(2026, 12, 26, 0, 0, 0, 0, time.Local))):
			t.Errorf("%q: %d s ending %v", c.input, got.DurationSecs, got.EndTime)
		}
	}
}
