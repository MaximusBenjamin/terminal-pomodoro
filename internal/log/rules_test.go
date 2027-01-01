package log

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// The cases of F25, typed into the Log on Wednesday 23 December 2026 at 15:00,
// with an account and in offline use.

const tooLong = "A session lasts 1 second to 2 hours. Enter longer study as separate sessions."

// dec is a time on a day of December 2026.
func dec(day int, hm string) time.Time {
	t, err := time.ParseInLocation("2 15:04", fmt.Sprintf("%d %s", day, hm), time.Local)
	if err != nil {
		panic(err)
	}
	return time.Date(2026, 12, day, t.Hour(), t.Minute(), 0, 0, time.Local)
}

// typedAt sets when things are typed.
func typedAt(t *testing.T, now time.Time) {
	old := timeNow
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = old })
}

// world is a made-up account, or an offline one, with the subjects Maths and art.
type world struct {
	t   *testing.T
	a   *fakeAccount // nil in offline use
	c   *api.Client
	ids map[string]int
}

func newWorld(t *testing.T, offline bool) *world {
	t.Helper()
	typedAt(t, dec(23, "15:00"))
	w := &world{t: t, ids: map[string]int{}}
	if !offline {
		w.a, w.c = newFakeAccount(t)
		for _, name := range []string{"Maths", "art"} {
			w.ids[name] = w.a.habit(name, false)
		}
		return w
	}
	emptyHome(t)
	t.Setenv(api.EnvSupabaseURL, "")
	t.Setenv(api.EnvSupabaseAnonKey, "")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Maths", "art"} {
		id, err := c.AddHabit(name, "#ff9e64")
		if err != nil {
			t.Fatal(err)
		}
		w.ids[name] = id
	}
	w.c = c
	return w
}

// add stores a session as it is, whatever it overlaps.
func (w *world) add(subject string, start time.Time, secs int) {
	w.t.Helper()
	if w.a != nil {
		w.a.session(w.ids[subject], secs, start)
		return
	}
	if err := w.c.CreateManualSession(w.ids[subject], start, start.Add(time.Duration(secs)*time.Second), secs); err != nil {
		w.t.Fatal(err)
	}
}

// sessions is what is saved, by start: "art 23 14:00 3600".
func (w *world) sessions() []string {
	w.t.Helper()
	all, err := w.c.AllSessionsWithHabits()
	if err != nil {
		w.t.Fatal(err)
	}
	slices.SortFunc(all, func(a, b api.SessionWithHabit) int { return a.StartTime.Compare(b.StartTime) })
	out := []string{}
	for _, s := range all {
		name := ""
		for n, id := range w.ids {
			if id == s.HabitID {
				name = n
			}
		}
		out = append(out, fmt.Sprintf("%s %s %d", name, s.StartTime.Local().Format("2 15:04"), s.ActualSecs))
	}
	return out
}

func (w *world) want(sessions ...string) {
	w.t.Helper()
	if got := w.sessions(); !slices.Equal(got, sessions) {
		w.t.Errorf("saved %q, want %q", got, sessions)
	}
}

// id is the session that starts then.
func (w *world) id(start time.Time) int {
	w.t.Helper()
	all, err := w.c.AllSessionsWithHabits()
	if err != nil {
		w.t.Fatal(err)
	}
	for _, s := range all {
		if s.StartTime.Equal(start) {
			return s.ID
		}
	}
	w.t.Fatalf("no session at %v", start)
	return 0
}

// timer notes a run of this computer, as a window does.
func (w *world) timer(state, subject string, start time.Time, elapsed int) {
	w.t.Helper()
	dir, err := api.DataDir()
	if err != nil {
		w.t.Fatal(err)
	}
	user := "made-up-user"
	if w.a == nil {
		user = "offline"
	}
	dir = filepath.Join(dir, "runs", user)
	data, _ := json.Marshal(api.RunNote{Version: 1, State: state, Elapsed: elapsed,
		Parts: []api.RunPart{{HabitID: w.ids[subject], Start: start}}})
	if err := os.MkdirAll(dir, 0700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1-0001.json"), data, 0600); err != nil {
		w.t.Fatal(err)
	}
}

// saved types text, which is to be saved.
func saved(t *testing.T, m Model, text string) Model {
	t.Helper()
	m = enter(m, text)
	if m.IsEditing() {
		t.Errorf("%q was not saved:\n%s", text, screen(m))
		m = press(m, "esc")
	}
	return m
}

// refused types text, which is to stay in its field with the reason.
func refused(t *testing.T, m Model, text, reason string) Model {
	t.Helper()
	m = enter(m, text)
	if s := screen(m); !m.IsEditing() || !strings.Contains(s, "> "+text) || !strings.Contains(s, "⚠ "+reason) {
		t.Errorf("%q: want it kept with %q:\n%s", text, reason, s)
	}
	return press(m, "esc")
}

// edit changes the session that starts then to text.
func edit(t *testing.T, w *world, m Model, start time.Time, text string) Model {
	t.Helper()
	m = selectSession(t, reload(m), w.id(start))
	m = press(m, "e")
	m.input.SetValue(text)
	return press(m, "enter")
}

func changed(t *testing.T, w *world, m Model, start time.Time, text string) Model {
	t.Helper()
	m = edit(t, w, m, start, text)
	if m.IsEditing() {
		t.Errorf("%q was not saved:\n%s", text, screen(m))
		m = press(m, "esc")
	}
	return m
}

func notChanged(t *testing.T, w *world, m Model, start time.Time, text, reason string) Model {
	t.Helper()
	before := w.sessions()
	m = edit(t, w, m, start, text)
	if s := screen(m); !m.IsEditing() || !strings.Contains(s, "> "+text) || !strings.Contains(s, "⚠ "+reason) {
		t.Errorf("%q: want it kept with %q:\n%s", text, reason, s)
	}
	w.want(before...)
	return press(m, "esc")
}

func bothKinds(t *testing.T, f func(t *testing.T, offline bool)) {
	t.Run("account", func(t *testing.T) { f(t, false) })
	t.Run("offline use", func(t *testing.T) { f(t, true) })
}

// B59: in a window left open in offline use, another window moves the offline
// hours to an account, which sets the file aside. Typed lines are still saved.
func TestB59TypedInAWindowLeftOpen(t *testing.T) {
	w := newWorld(t, true)
	m := open(w.c)
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "offline.json"), filepath.Join(dir, "offline-uploaded-20261223-150000.json")); err != nil {
		t.Fatal(err)
	}
	m = saved(t, reload(m), "30m math")
	saved(t, m, "30m art")
	w.want("art 23 14:00 1800", "Maths 23 14:30 1800")
}

// B52: a typed time that is taken, or a session over 2 hours, is refused and
// the text stays; a free time is saved as typed.
func TestB52TypedTime(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		w := newWorld(t, offline)
		w.add("Maths", dec(23, "13:00"), 3600)
		w.add("Maths", dec(8, "09:00"), 3600)
		m := open(w.c)
		before := w.sessions()
		const today = "That overlaps Maths 13:00-14:00 today. Nothing was saved."
		m = refused(t, m, "1:30pm to 2:30pm art", today)
		m = refused(t, m, "30m art at 1:15pm", today)
		m = refused(t, m, "9:30am to 10:30am art 8 december", "That overlaps Maths 09:00-10:00 on 8 December. Nothing was saved.")
		m = refused(t, m, "3h art", tooLong)
		m = refused(t, m, "2h1m art", tooLong)
		m = refused(t, m, "9 to 5pm art yesterday", tooLong)
		w.want(before...)
		if pending, said := leftOnThisComputer(t, w.c); pending != 0 || len(said) != 0 {
			t.Errorf("left on this computer: %d waiting, %v", pending, said)
		}

		// Sessions that only touch Maths.
		m = saved(t, m, "2pm to 3pm art")
		m = saved(t, m, "12pm to 1pm art")
		m = saved(t, m, "2h art yesterday")
		m = refused(t, m, "11am to 11:30am Maths yesterday", "That overlaps art 10:00-12:00 yesterday. Nothing was saved.")
		w.want("Maths 8 09:00 3600", "art 22 10:00 7200", "art 23 12:00 3600", "Maths 23 13:00 3600", "art 23 14:00 3600")
		if notes := w.c.OverlapNotes(); len(notes) != 0 {
			t.Errorf("messages %+v", notes)
		}

		// A narrow window shows the whole reason, and the keys.
		m, _ = m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
		m = enter(m, "1:30pm to 2:30pm art")
		if s := strings.Join(strings.Fields(screen(m)), " "); !strings.Contains(s, today) || !strings.Contains(s, "[enter] save [esc] cancel") {
			t.Errorf("at 50 columns:\n%s", screen(m))
		}
	})
}

// B52: the time a timer on this computer has counted is taken too.
func TestB52TimeOfTheTimer(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		const reason = "That overlaps the timer, which has been on Maths since 13:05. Nothing was saved."
		for _, state := range []string{"running", "paused", "asking"} {
			w := newWorld(t, offline)
			w.timer(state, "Maths", dec(23, "13:05"), 1800)
			m := open(w.c)
			m = refused(t, m, "1:10pm to 1:20pm art", reason)
			m = refused(t, m, "30m art at 12:45pm", reason)
			m = saved(t, m, "30m art at 1:36pm")
			w.want("art 23 13:36 1800")
		}
	})
}

// B52 with no server: a session in the Log's list is found, one that is not is
// saved and cut later, with a message.
func TestB52NoServer(t *testing.T) {
	w := newWorld(t, false)
	w.add("Maths", dec(23, "13:00"), 3600)
	m := open(w.c)
	w.add("art", dec(23, "10:00"), 3600) // by the phone
	w.a.set(func() { w.a.mode = "down" })
	m = refused(t, m, "1:30pm to 2:30pm art", "That overlaps Maths 13:00-14:00 today. Nothing was saved.")
	m = saved(t, m, "10:30am to 11:30am Maths")
	if !strings.Contains(screen(m), keptLine) {
		t.Errorf("not said to be offline:\n%s", screen(m))
	}
	// What waits is taken too.
	refused(t, m, "11am to 12pm art", "That overlaps Maths 10:30-11:30 today. Nothing was saved.")
	w.a.set(func() { w.a.mode = "" })
	w.c.SendPending()
	w.want("art 23 10:00 3600", "Maths 23 11:00 1800", "Maths 23 13:00 3600")
	if notes := w.c.OverlapNotes(); len(notes) != 1 {
		t.Errorf("messages %+v", notes)
	}
}

// B52 with a server that does not answer at all: the session is on this
// computer within 6 seconds, and the keys work meanwhile.
func TestB52ServerHangs(t *testing.T) {
	w := newWorld(t, false)
	m := open(w.c)
	w.a.set(func() { w.a.mode = "hang" })
	m = press(m, "a")
	m.input.SetValue("2pm to 3pm art")
	began := time.Now()
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if took := time.Since(began); took > 200*time.Millisecond || !strings.Contains(screen(m), "Add: Saving…") {
		t.Errorf("enter took %v:\n%s", took, screen(m))
	}
	ended := make(chan tea.Msg, 1)
	go func() { ended <- cmd() }()
	m = press(m, "esc", "a", "esc", "j", "k")
	select {
	case msg := <-ended:
		m = drive(m, func() tea.Msg { return msg })
	case <-time.After(6 * time.Second):
		t.Fatal("not kept within 6 seconds")
	}
	if pending, _ := leftOnThisComputer(t, w.c); pending != 1 || !strings.Contains(screen(m), keptLine) {
		t.Errorf("%d waiting:\n%s", pending, screen(m))
	}
	w.a.set(func() { w.a.mode = "" })
	w.c.SendPending()
	w.want("art 23 14:00 3600")
}

// B53: without a typed time the nearest free time of the day is used.
func TestB53NoTimeTyped(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		for _, tt := range []struct {
			name   string
			before func(w *world)
			texts  []string
			want   []string // the new sessions
		}{
			{"nothing stored", func(*world) {}, []string{"30m art"}, []string{"art 23 14:30 1800"}},
			{"14:20-14:50 taken", func(w *world) { w.add("Maths", dec(23, "14:20"), 1800) },
				[]string{"30m art"}, []string{"art 23 13:50 1800"}},
			{"the timer since 14:00", func(w *world) { w.timer("running", "Maths", dec(23, "14:00"), 3600) },
				[]string{"30m art"}, []string{"art 23 13:30 1800"}},
			{"twice yesterday", func(*world) {}, []string{"30m art yesterday", "30m art yesterday"},
				[]string{"art 22 11:00 1800", "art 22 11:30 1800"}},
			{"yesterday full to noon", func(w *world) {
				for _, from := range []string{"04:00", "06:00", "08:00", "10:00"} {
					w.add("Maths", dec(22, from), 7200)
				}
			}, []string{"30m art yesterday"}, []string{"art 22 12:00 1800"}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				w := newWorld(t, offline)
				tt.before(w)
				m := open(w.c)
				want := append(w.sessions(), tt.want...)
				for _, text := range tt.texts {
					m = saved(t, m, text)
				}
				got := w.sessions()
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("saved %q, want %q", got, want)
				}
			})
		}

		t.Run("no room", func(t *testing.T) {
			w := newWorld(t, offline)
			for _, from := range []string{"04:00", "06:00", "08:00", "10:00", "12:00"} {
				w.add("Maths", dec(23, from), 7200)
			}
			w.add("Maths", dec(23, "14:00"), 3600)
			before := w.sessions()
			refused(t, open(w.c), "30m art", "There is no free 0.5h on 23 December. Type a start time, or a shorter length.")
			w.want(before...)
		})

		t.Run("at 4:10", func(t *testing.T) {
			w := newWorld(t, offline)
			typedAt(t, dec(23, "04:10"))
			saved(t, open(w.c), "30m art")
			w.want("art 23 03:40 1800")
		})
	})
}

// B54 (a): of a stored pair that overlaps, one may be changed where it takes no
// new time, and not moved onto a third.
func TestB54StoredOverlap(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		w := newWorld(t, offline)
		w.add("Maths", dec(23, "09:00"), 3600)
		w.add("art", dec(23, "09:30"), 3600)
		w.add("Maths", dec(23, "12:00"), 1800)
		m := open(w.c)
		at := dec(23, "09:30")
		m = changed(t, w, m, at, "60m Maths 9:30am today")
		m = changed(t, w, m, at, "30m Maths 9:30am today")
		w.want("Maths 23 09:00 3600", "Maths 23 09:30 1800", "Maths 23 12:00 1800")
		notChanged(t, w, m, at, "30m Maths 12pm today", "That overlaps Maths 12:00-12:30 today. Nothing was changed.")
	})
}

// B54 (b): a stored session of 5 hours keeps its length or becomes one of 2
// hours at most.
func TestB54StoredFiveHours(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		w := newWorld(t, offline)
		w.add("Maths", dec(22, "04:00"), 18000)
		m := open(w.c)
		at := dec(22, "04:00")
		m = changed(t, w, m, at, "300m art 4am 22 december")
		w.want("art 22 04:00 18000")
		m = notChanged(t, w, m, at, "3h art 4am 22 december", tooLong)
		changed(t, w, m, at, "2h art 4am 22 december")
		w.want("art 22 04:00 7200")
	})
}

// B54 (c, d): a change to a taken time is refused with the name, the session's
// own time never counts, and without a typed time a free one is used.
func TestB54Move(t *testing.T) {
	bothKinds(t, func(t *testing.T, offline bool) {
		w := newWorld(t, offline)
		w.add("Maths", dec(23, "10:00"), 3600)
		w.add("art", dec(23, "11:00"), 3600)
		m := open(w.c)
		m = notChanged(t, w, m, dec(23, "10:00"), "60m Maths 11am today", "That overlaps art 11:00-12:00 today. Nothing was changed.")
		m = changed(t, w, m, dec(23, "10:00"), "60m Maths 10am today")
		m = changed(t, w, m, dec(23, "10:00"), "60m Maths 9:30am today")
		w.want("Maths 23 09:30 3600", "art 23 11:00 3600")

		w.add("art", dec(23, "14:30"), 1800)
		changed(t, w, m, dec(23, "09:30"), "20m Maths")
		w.want("art 23 11:00 3600", "Maths 23 14:10 1200", "art 23 14:30 1800")
	})
}
