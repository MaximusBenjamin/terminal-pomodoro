package api

import (
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// F25. The cases as a person meets them are in internal/log/rules_test.go.

// noTime is a session typed without a time at now: for today it ends now, for
// an earlier day at noon.
func noTime(seconds int, daysAgo int, now time.Time) NewSession {
	end := now
	if daysAgo > 0 {
		end = time.Date(now.Year(), now.Month(), now.Day()-daysAgo, 12, 0, 0, 0, now.Location())
	}
	return NewSession{HabitID: 1, ActualSeconds: seconds, Start: end.Add(-time.Duration(seconds) * time.Second)}
}

// B53, generated: 5,000 made-up days, each filled with sessions typed without a
// time until one is refused. None overlaps another, each stays in its day or
// ends where it was guessed, and one is refused only when no gap is long enough.
func TestB53Generated(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Logf("seed %d", seed)
	placeGenerated(t, seed, time.Local)

	// One that failed on the night the clock went forward.
	zone, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	placeGenerated(t, 2, zone)
}

func placeGenerated(t *testing.T, seed int64, zone *time.Location) {
	r := rand.New(rand.NewSource(seed))
	placed, refused := 0, 0
	for day := range 5000 {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, zone).AddDate(0, 0, day%330).
			Add(time.Duration(r.Intn(86400)) * time.Second)
		ago := r.Intn(3)
		guess := noTime(60, ago, now)
		from, until := placeWindow(guess.Start.Add(time.Minute), now)

		var taken []Span // what was there before, some of it overlapping
		for range r.Intn(8) {
			taken = append(taken, Span{Start: from.Add(time.Duration(r.Intn(86400)-7200) * time.Second), Seconds: 1 + r.Intn(7200)})
		}
		for tries := 0; ; tries++ {
			if tries > 2000 {
				t.Fatalf("day %d never fills", day)
			}
			n := noTime(60*(1+r.Intn(120)), ago, now)
			latestEnd := n.Start.Add(time.Duration(n.ActualSeconds) * time.Second)
			start, clash, err := settle(n, true, taken, now)
			if clash != nil {
				t.Fatalf("day %d: a clash with %+v", day, *clash)
			}
			// Is there a free stretch that long? Tried at the latest end and
			// against every edge, which is where one can begin.
			starts := []time.Time{latestEnd.Add(-time.Duration(n.ActualSeconds) * time.Second), from}
			for _, o := range taken {
				starts = append(starts, o.End())
			}
			free := func(at time.Time) bool {
				end := at.Add(time.Duration(n.ActualSeconds) * time.Second)
				return !slices.ContainsFunc(taken, func(o Span) bool { return o.Start.Before(end) && at.Before(o.End()) })
			}
			room := slices.ContainsFunc(starts, func(at time.Time) bool {
				end := at.Add(time.Duration(n.ActualSeconds) * time.Second)
				return free(at) && (end.Equal(latestEnd) || !at.Before(from) && !end.After(until))
			})
			if err != nil {
				if !errors.Is(err, ErrNoRoom) || room {
					t.Fatalf("day %d: %ds refused (%v), room: %v, taken %+v", day, n.ActualSeconds, err, room, taken)
				}
				refused++
				break
			}
			got := Span{Start: start, Seconds: n.ActualSeconds}
			if !room || !free(start) || got.End().After(now) ||
				!got.End().Equal(latestEnd) && (start.Before(from) || got.End().After(until)) {
				t.Fatalf("day %d, now %v: %ds placed at %v (window %v to %v), taken %+v",
					day, now, n.ActualSeconds, start, from, until, taken)
			}
			taken = append(taken, got)
			placed++
		}
	}
	t.Logf("%d placed, %d days ended full", placed, refused)
}

// Several windows type at once, with a time and without, online and in offline
// use: what is stored never overlaps, and each entry is stored or refused.
func TestB53TwoWindowsAtOnce(t *testing.T) {
	now := time.Date(2026, 1, 5, 15, 0, 0, 0, time.UTC)
	for _, offline := range []bool{false, true} {
		for round := range 25 {
			name := fmt.Sprintf("online %d", round)
			if offline {
				name = fmt.Sprintf("offline %d", round)
			}
			t.Run(name, func(t *testing.T) {
				d := &database{}
				var first *Client
				if offline {
					offlineHome(t)
					var err error
					if first, err = NewOfflineClient(); err != nil {
						t.Fatal(err)
					}
					if _, err := first.AddHabit("Maths", "#ff9e64"); err != nil {
						t.Fatal(err)
					}
				} else {
					testhome.New(t)
					first = testClient(t, d.ServeHTTP)
				}
				const windows, each = 4, 5
				var saved []Span
				var mu sync.Mutex
				var wg sync.WaitGroup
				for w := range windows {
					c := otherWindow(first)
					if offline {
						var err error
						if c, err = NewOfflineClient(); err != nil {
							t.Fatal(err)
						}
					}
					r := rand.New(rand.NewSource(int64(round*windows + w)))
					wg.Add(1)
					go func() {
						defer wg.Done()
						for range each {
							n := noTime(60*(1+r.Intn(120)), 0, now)
							placed := r.Intn(2) == 0
							if !placed {
								n.Start = now.Add(-time.Duration(3+r.Intn(8)) * time.Hour)
							}
							kept, err := c.LogSession(n, placed, nil, now)
							var refusal Refusal
							switch {
							case errors.As(err, &refusal):
								if placed || !strings.HasPrefix(err.Error(), "That overlaps Maths ") {
									t.Errorf("placed %v: %v", placed, err)
								}
							case errors.Is(err, ErrNoRoom) && placed:
							case err != nil || kept:
								t.Errorf("kept %v, err %v", kept, err)
							default:
								mu.Lock()
								saved = append(saved, Span{Start: n.Start, Seconds: n.ActualSeconds})
								mu.Unlock()
							}
						}
					}()
				}
				wg.Wait()
				var stored []Span
				if offline {
					ss, err := first.AllSessionsWithHabits()
					if err != nil {
						t.Fatal(err)
					}
					for _, s := range ss {
						stored = append(stored, Span{Start: s.StartTime, Seconds: s.ActualSecs})
					}
				} else {
					for _, s := range d.stored {
						stored = append(stored, s.span())
					}
				}
				if len(stored) != len(saved) {
					t.Errorf("%d stored, %d entries said saved", len(stored), len(saved))
				}
				for i, a := range stored {
					for _, b := range stored[i+1:] {
						if Overlaps(a, b) {
							t.Errorf("stored overlap: %+v and %+v", a, b)
						}
					}
				}
			})
		}
	}
}

// B52: a run noted on this computer takes its time, part by part; a running one
// 10 seconds more than noted, because it is noted only every 10 seconds.
func TestB52TimerNote(t *testing.T) {
	testhome.New(t)
	c := windowClient("http://127.0.0.1:1")
	parts := []RunPart{{HabitID: 1, From: 0, Start: on("09:00")}, {HabitID: 2, From: 600, Start: on("09:30")}}
	for _, tt := range []struct {
		note RunNote
		want []string
	}{
		{RunNote{State: "running", Elapsed: 900, Parts: parts}, []string{"1 09:00:00+600", "2 09:30:00+310"}},
		{RunNote{State: "paused", Elapsed: 900, Parts: parts}, []string{"1 09:00:00+600", "2 09:30:00+300"}},
		{RunNote{State: "asking", Elapsed: 600, Parts: parts[:1]}, []string{"1 09:00:00+600"}},
		{RunNote{State: "saving", Sessions: []NewSession{{HabitID: 2, ActualSeconds: 60, Start: on("08:00")}}},
			[]string{"2 08:00:00+60"}},
	} {
		run := c.NewRun(on("09:00"))
		tt.note.Version, run.Note = 1, tt.note
		if err := run.Write(false); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range c.noteSpans() {
			got = append(got, fmt.Sprintf("%d %s+%d", s.HabitID, s.Start.UTC().Format("15:04:05"), s.Seconds))
		}
		slices.Sort(got)
		slices.Sort(tt.want)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.note.State, got, tt.want)
		}
		run.Remove()
	}
}

// In offline use a window can still log by hand on a subject that another
// window has since moved out of the file, to an account.
func TestF25LogAfterTheSubjectMoved(t *testing.T) {
	offlineHome(t)
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.AddHabit("Maths", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListHabits(); err != nil {
		t.Fatal(err)
	}
	if err := c.local.update(func(d *offlineData) error { d.Habits = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	n := noTime(600, 0, now)
	n.HabitID = id
	if _, err := c.LogSession(n, true, nil, now); err != nil {
		t.Fatal(err)
	}
	if ss, err := c.AllSessionsWithHabits(); err != nil || len(ss) != 1 || ss[0].HabitName != "Maths" {
		t.Errorf("%v %+v", err, ss)
	}
}

// B54: a change the database refuses is put in the same words, and the change
// is sent with the header that asks it to check.
func TestB54DatabaseRefusal(t *testing.T) {
	start := time.Now().Truncate(time.Second)
	at := start.Local().Format("15:04") + "-" + start.Add(time.Minute).Local().Format("15:04")
	for _, tt := range []struct{ reply, want string }{
		{`{"code":"PT429","hint":"tpom_overlap","details":"{\"id\":7,\"start_time\":\"` + start.UTC().Format(time.RFC3339) + `\",\"actual_seconds\":60}"}`,
			"That overlaps Maths " + at + " today. Nothing was changed."},
		{`{"code":"PT429","hint":"tpom_too_long"}`, ErrTooLong.Error()},
		{`{"message":"slow down"}`, ""},
	} {
		header := ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				w.Write([]byte(`[{"habits":{"name":"Maths"}}]`))
				return
			}
			header = r.Header.Get("X-Tpom-Rules")
			w.WriteHeader(429)
			w.Write([]byte(tt.reply))
		}))
		err := windowClient(srv.URL).UpdateSession(1, 1, start, 60, 0)
		srv.Close()
		var refusal Refusal
		var apiErr *APIError
		switch {
		case header != "1":
			t.Errorf("header %q", header)
		case tt.want == "" && !(errors.As(err, &apiErr) && apiErr.Status == 429):
			t.Errorf("err %v, want it as it came", err)
		case tt.want != "" && !(errors.As(err, &refusal) && err.Error() == tt.want):
			t.Errorf("err %v, want %q", err, tt.want)
		}
	}
}
