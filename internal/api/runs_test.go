package api

import (
	"encoding/json"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newRun(t *testing.T, c *Client, start time.Time, state string, elapsed int) *Run {
	t.Helper()
	r := c.NewRun(start)
	if r == nil {
		t.Fatal("no run")
	}
	r.Note = RunNote{PlannedMinutes: 25, Elapsed: elapsed, State: state,
		Parts: []RunPart{{HabitID: 1, Start: start}}}
	if err := r.Write(true); err != nil {
		t.Fatal(err)
	}
	return r
}

// The note is the file the plan describes, only its owner has it, and another
// window gets it, oldest first, once the owner is gone.
func TestB29NoteBelongsToItsWindow(t *testing.T) {
	offlineHome(t)
	a, b := windowClient(deadURL), windowClient(deadURL)
	start := time.Date(2026, 12, 23, 14, 5, 0, 0, time.FixedZone("", 3600))
	later := newRun(t, a, start.Add(time.Hour), "running", 80)
	first := newRun(t, a, start, "paused", 70)

	dir, _ := DataDir()
	data, err := os.ReadFile(first.path)
	if err != nil || filepath.Dir(first.path) != filepath.Join(dir, "runs", "user-a") {
		t.Fatalf("%s: %v", first.path, err)
	}
	var note map[string]interface{}
	if err := json.Unmarshal(data, &note); err != nil {
		t.Fatal(err)
	}
	delete(note, "updated_at")
	got, _ := json.Marshal(note)
	want := `{"elapsed":70,"parts":[{"from":0,"habit_id":1,"start":"2026-12-23T14:05:00+01:00"}],` +
		`"planned_minutes":25,"sessions":null,"state":"paused","version":1}`
	if string(got) != want {
		t.Errorf("note %s\nwant %s", got, want)
	}

	if runs := b.FreeRuns(); len(runs) != 0 {
		t.Fatalf("B got %d notes of the open window A", len(runs))
	}
	first.lock.Unlock() // A is gone
	later.lock.Unlock()
	runs := b.FreeRuns()
	if len(runs) != 2 || runs[0].Note.Elapsed != 70 || runs[1].Note.Elapsed != 80 {
		t.Fatalf("B got %+v", runs)
	}
	if again := a.FreeRuns(); len(again) != 0 {
		t.Errorf("a third window got %d notes B has", len(again))
	}
	runs[0].Remove()
	runs[1].lock.Unlock()
	if rest := b.FreeRuns(); len(rest) != 1 || rest[0].Note.Elapsed != 80 {
		t.Errorf("after removing one: %+v", rest)
	} else {
		rest[0].Free()
	}
}

// B32: one window at a time holds the running lock, per account.
func TestB32RunningLock(t *testing.T) {
	offlineHome(t)
	off, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	a, b := windowClient(deadURL), windowClient(deadURL)
	unlock, ok := a.LockRunning()
	if !ok {
		t.Fatal("A cannot take it")
	}
	if _, ok := b.LockRunning(); ok {
		t.Fatal("B took it while A has it")
	}
	if other, ok := off.LockRunning(); !ok {
		t.Error("offline use is another folder")
	} else {
		other()
	}
	unlock()
	if unlock, ok = b.LockRunning(); !ok {
		t.Fatal("B cannot take it after A")
	}
	unlock()
}

// cutOff is how far a window gets with a save before it is gone.
type cutOff int

const (
	beforeSaving cutOff = iota // the note says "asking"
	afterSaving                // the note says "saving"
	afterKeeping               // the rows are on this computer
	afterSending               // and on the server, the note still there
	complete
)

// saveUpTo saves the run's session as a window does, and is gone after at.
// sent tells whether the server was tried.
func saveUpTo(t *testing.T, c *Client, r *Run, at cutOff) {
	t.Helper()
	defer r.lock.Unlock() // what a dying window leaves behind: a free lock
	s := []NewSession{{HabitID: r.Note.Parts[0].HabitID, PlannedMinutes: r.Note.PlannedMinutes,
		ActualSeconds: r.Note.Elapsed, Start: r.Note.Parts[0].Start}}
	if at == beforeSaving {
		return
	}
	r.Saving(s)
	if at == afterSaving {
		return
	}
	keep(t, c, s...)
	if at == afterKeeping {
		return
	}
	if at == afterSending {
		c.SendPending()
		return
	}
	r.Remove()
}

// B29: kill between every two steps of saving, and again while the next start
// finishes it, over a server that loses replies and drops requests: always
// exactly one session.
func TestB29SavingExactlyOnce(t *testing.T) {
	const cases = 600
	steps := map[string]int{}
	for seed := range uint64(cases) {
		rng := rand.New(rand.NewPCG(seed, 29))
		offlineHome(t)
		p := &pretend{mode: "ok"}
		srv := httptest.NewServer(p)
		offline := seed%3 == 0
		window := func() *Client { // a new process: it remembers nothing
			if !offline {
				return windowClient(srv.URL)
			}
			c, err := NewOfflineClient()
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		if offline {
			if _, err := window().AddHabit("maths", "#fff"); err != nil {
				t.Fatal(err)
			}
		}
		server := func() { p.set([]string{"ok", "ok", "down", "500", "lost-once"}[rng.IntN(5)]) }

		// The window that runs the timer, stopped somewhere in saving.
		c := window()
		start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
		r := newRun(t, c, start, "asking", 70)
		first := cutOff(rng.IntN(int(complete) + 1))
		server()
		saveUpTo(t, c, r, first)
		path := []string{[]string{"asking", "saving", "kept", "sent", "done"}[first]}

		// Later starts, some of which are cut off too.
		for start := 0; ; start++ {
			c = window()
			server()
			last := start == 4
			if last {
				p.set("ok")
			}
			for _, r := range c.FreeRuns() {
				at := cutOff(rng.IntN(int(complete) + 1))
				if last {
					at = complete
				}
				switch {
				case r.Note.State != "saving": // offered, answered with y
					saveUpTo(t, c, r, at)
				case at == beforeSaving || at == afterSaving:
					r.lock.Unlock()
				case at == afterKeeping || at == afterSending:
					if err := c.keepAgain(r.Note.Sessions); err != nil {
						t.Fatal(err)
					}
					if at == afterSending {
						c.SendPending()
					}
					r.lock.Unlock()
				default:
					c.FinishSaving(r)
				}
				path = append(path, []string{"asking", "saving", "kept", "sent", "done"}[at])
			}
			if !offline && c.PendingSessions() > 1 {
				t.Fatalf("seed %d, %s: the session is queued %d times", seed, strings.Join(path, " > "), c.PendingSessions())
			}
			c.SendPending()
			if last {
				break
			}
		}

		got := len(p.sessions())
		if offline {
			all, err := c.AllSessionsWithHabits()
			if err != nil {
				t.Fatal(err)
			}
			got = len(all)
		}
		left := len(window().FreeRuns())
		if got != 1 || left != 0 || (!offline && c.PendingSessions() != 0) {
			t.Fatalf("seed %d, offline=%v, %s: %d sessions, %d notes left", seed, offline, strings.Join(path, " > "), got, left)
		}
		steps[path[0]]++
		srv.Close()
	}
	t.Logf("%d cases, first cut: %v", cases, steps)
}
