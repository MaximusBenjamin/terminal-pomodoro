package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// G3: offline runs that tpom was closed during move to the account with the
// offline hours: from a minute on, without a question; shorter ones are dropped.
// This uses only what the old code offered, so it runs on it too.
func TestG3LeftoverOfflineRunsMoveAlong(t *testing.T) {
	var posted []map[string]interface{}
	client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/rest/v1/sessions" {
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &posted); err != nil {
				t.Error(err)
			}
			return
		}
		if r.Method == "POST" {
			w.Write([]byte(`[{"id":1}]`))
			return
		}
		if r.URL.Path == "/rest/v1/user_settings" {
			w.Write([]byte(`{"setup_done":true}`))
			return
		}
		w.Write([]byte(`[]`))
	})
	offline, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	habit, err := offline.AddHabit("Maths", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(dir, "runs", "offline")
	if err := os.MkdirAll(runs, 0700); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for name, run := range map[string]struct {
		elapsed int
		state   string
	}{"1-0000": {70, "running"}, "2-0000": {59, "paused"}, "3-0000": {600, "asking"}} {
		at := start.Add(time.Duration(name[0]-'0') * 15 * time.Minute).Format(time.RFC3339)
		note := fmt.Sprintf(`{"version":1,"planned_minutes":25,"elapsed":%d,"state":%q,"parts":[{"habit_id":%d,"from":0,"start":%q}],"updated_at":%q}`,
			run.elapsed, run.state, habit, at, at)
		if err := os.WriteFile(filepath.Join(runs, name+".json"), []byte(note), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := moveOfflineData(client); err != nil {
		t.Fatal(err)
	}
	var seconds []float64
	for _, row := range posted {
		seconds = append(seconds, row["actual_seconds"].(float64))
	}
	if fmt.Sprint(seconds) != "[70 600]" {
		t.Errorf("sessions of %v seconds arrived, want 70 and 600", seconds)
	}
	if left, _ := filepath.Glob(filepath.Join(runs, "*.json")); len(left) != 0 {
		t.Errorf("notes left: %v", left)
	}
}

// killedMoveEnv marks the tpom that TestG3KilledWhileRunsMoveAlong starts and
// kills.
const killedMoveEnv = "TPOM_TEST_MOVE"

func TestG3MoveChild(t *testing.T) {
	if os.Getenv(killedMoveEnv) == "" {
		return
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = moveOfflineData(c) // fails while the server does
}

// G3: tpom is killed at any moment while leftover offline runs move along, and
// started again, over and over. Every run arrives once.
func TestG3KilledWhileRunsMoveAlong(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Log("seed", seed)
	r := rand.New(rand.NewSource(seed))
	for round := 0; round < 12; round++ {
		var mu sync.Mutex
		down := true
		arrived := map[float64]int{} // by length, different for every run
		client, _ := quitting(t, func(w http.ResponseWriter, q *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case down:
				w.WriteHeader(500)
			case q.Method == "POST" && q.URL.Path == "/rest/v1/sessions":
				var rows []map[string]interface{}
				if err := json.NewDecoder(q.Body).Decode(&rows); err != nil {
					t.Error(err)
				}
				for _, row := range rows {
					arrived[row["actual_seconds"].(float64)]++
				}
			case q.Method == "POST":
				w.Write([]byte(`[{"id":1}]`))
			case q.URL.Path == "/rest/v1/user_settings":
				w.Write([]byte(`{"setup_done":true}`))
			default:
				w.Write([]byte(`[]`))
			}
		})
		offline, err := api.NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		habit, err := offline.AddHabit("Maths", "#ff0000")
		if err != nil {
			t.Fatal(err)
		}
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		runs := filepath.Join(dir, "runs", "offline")
		if err := os.MkdirAll(runs, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "offline.json")

		want := map[float64]int{}
		for i := 0; i < 2+r.Intn(7); i++ {
			start := time.Now().Add(time.Duration(i-100) * time.Minute).Truncate(time.Second)
			note := api.RunNote{Version: 1, PlannedMinutes: 25, Elapsed: 100 + i, UpdatedAt: time.Now(),
				State: []string{"running", "paused", "asking", "saving"}[r.Intn(4)],
				Parts: []api.RunPart{{HabitID: habit, Start: start}}}
			if note.State == "saving" { // cut off before or after it was kept
				note.Sessions = []api.NewSession{{HabitID: habit, PlannedMinutes: 25, ActualSeconds: note.Elapsed, Start: start}}
				if r.Intn(2) == 0 {
					if err := offline.KeepSessions(append([]api.NewSession(nil), note.Sessions...)); err != nil {
						t.Fatal(err)
					}
				}
			}
			want[float64(note.Elapsed)] = 1
			data, err := json.Marshal(note)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runs, fmt.Sprintf("%d-%04x.json", start.UnixNano(), i)), data, 0600); err != nil {
				t.Fatal(err)
			}
		}

		// Killed as soon as the offline file changes, which is between keeping a
		// run and removing its note, or else at a random moment.
		for start := 0; start < 12; start++ {
			before, _ := os.Stat(file)
			child := exec.Command(os.Args[0], "-test.run=^TestG3MoveChild$")
			child.Env = append(os.Environ(), killedMoveEnv+"=1")
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				_ = child.Wait()
				close(done)
			}()
			var moment <-chan time.Time
			if r.Intn(4) == 0 {
				moment = time.After(time.Duration(r.Intn(60)) * time.Millisecond)
			}
		watch:
			for {
				select {
				case <-done:
					break watch
				case <-moment:
					break watch
				default:
				}
				if now, err := os.Stat(file); moment == nil && err == nil && (before == nil || !os.SameFile(before, now)) {
					break
				}
			}
			_ = child.Process.Kill()
			<-done
		}

		mu.Lock()
		down = false
		mu.Unlock()
		if _, err := moveOfflineData(client); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if fmt.Sprint(arrived) != fmt.Sprint(want) {
			t.Errorf("round %d: arrived (seconds:times) %v, want %v", round, arrived, want)
		}
		mu.Unlock()
		if left, _ := filepath.Glob(filepath.Join(runs, "*.json")); len(left) != 0 {
			t.Errorf("round %d: notes left: %v", round, left)
		}
	}
}

// keeping is a server that remembers what it stored and returns it: enough of
// the database for a move of offline hours.
type keeping struct {
	mu       sync.Mutex
	habits   []map[string]any
	sessions []map[string]any
	todos    []map[string]any
	// hang, once set to a request ("POST todos"), never answers it; hit is
	// told when it arrives.
	hang string
	hit  chan bool
}

func (k *keeping) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	request := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/rest/v1/")
	var rows []map[string]any
	if r.Method == "POST" {
		body, _ := io.ReadAll(r.Body)
		if json.Unmarshal(body, &rows) != nil {
			var row map[string]any
			if json.Unmarshal(body, &row) != nil {
				return // cut off by the kill: nothing is stored
			}
			rows = []map[string]any{row}
		}
	}
	k.mu.Lock()
	var out any = []any{}
	add := func(table *[]map[string]any) {
		for _, row := range rows {
			row["id"] = len(k.habits) + len(k.sessions) + len(k.todos) + 1
			*table = append(*table, row)
		}
		out = rows
	}
	// A page: the rows whose col is in the asked range, by col.
	page := func(table []map[string]any, col string) {
		found := []map[string]any{}
		moment := func(v any) time.Time {
			t, _ := time.Parse(time.RFC3339, fmt.Sprint(v))
			return t
		}
		for _, row := range table {
			keep := true
			for _, f := range r.URL.Query()[col] {
				op, value, _ := strings.Cut(f, ".")
				at, to := moment(row[col]), moment(value)
				keep = keep && !(op == "gte" && at.Before(to) || op == "lte" && at.After(to))
			}
			if keep {
				found = append(found, row)
			}
		}
		sort.SliceStable(found, func(i, j int) bool { return moment(found[i][col]).Before(moment(found[j][col])) })
		out = found[:min(len(found), 1000)]
	}
	switch request {
	case "GET habits":
		out = k.habits
		if k.habits == nil {
			out = []any{}
		}
	case "POST habits":
		add(&k.habits)
	case "GET sessions":
		page(k.sessions, "start_time")
	case "POST sessions":
		add(&k.sessions)
	case "GET todos":
		page(k.todos, "created_at")
	case "POST todos":
		add(&k.todos)
	default:
		out = map[string]any{"setup_done": true}
	}
	hang := k.hang == request
	if hang {
		k.hang = ""
	}
	k.mu.Unlock()
	if hang {
		k.hit <- true
		<-r.Context().Done() // stored, and the reply never comes
		return
	}
	json.NewEncoder(w).Encode(out)
}

// held is what the server stored, as sorted "seconds" of sessions and texts of
// to-dos.
func (k *keeping) held() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for _, s := range k.sessions {
		out = append(out, fmt.Sprint(s["actual_seconds"]))
	}
	for _, t := range k.todos {
		out = append(out, fmt.Sprint(t["text"]))
	}
	sort.Strings(out)
	return fmt.Sprint(out)
}

// offlineHours fills the offline file with three sessions and two to-dos, and
// says what the server then has to hold.
func offlineHours(t *testing.T) string {
	t.Helper()
	off, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := off.AddHabit("Maths", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		keep := []api.NewSession{{HabitID: id, PlannedMinutes: 25, ActualSeconds: 600 + i, Completed: true,
			Start: time.Now().Add(-time.Duration(i+2) * time.Hour)}}
		if err := off.KeepSessions(keep); err != nil {
			t.Fatal(err)
		}
	}
	done, err := off.AddTodo("read")
	if err != nil {
		t.Fatal(err)
	}
	if err := off.ToggleTodo(done.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := off.AddTodo("write"); err != nil {
		t.Fatal(err)
	}
	return "[600 601 602 read write]"
}

func moveChild(t *testing.T) *exec.Cmd {
	t.Helper()
	child := exec.Command(os.Args[0], "-test.run=^TestG3MoveChild$")
	child.Env = append(os.Environ(), killedMoveEnv+"=1")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	return child
}

// B55.6: tpom is killed after the server stored what it was sent, at each
// request of the move in turn, and started again: every session and to-do once,
// the offline file set aside, and the text names all sessions.
func TestB55KilledAfterTheUpload(t *testing.T) {
	for _, request := range []string{"POST sessions", "POST todos", "GET user_settings"} {
		t.Run(request, func(t *testing.T) {
			server := &keeping{hang: request, hit: make(chan bool, 1)}
			client, _ := quitting(t, server.ServeHTTP)
			want := offlineHours(t)
			child := moveChild(t)
			select {
			case <-server.hit:
			case <-time.After(30 * time.Second):
				t.Fatal("the request never came")
			}
			_ = child.Process.Kill()
			_ = child.Wait()
			text, err := moveOfflineData(client)
			if err != nil {
				t.Fatal(err)
			}
			if got := server.held(); got != want {
				t.Errorf("the server holds %s, want %s", got, want)
			}
			if api.HasOfflineData() {
				t.Error("the offline file is still there")
			}
			if !strings.HasPrefix(text, "Your 3 offline sessions (") {
				t.Errorf("said %q", text)
			}
		})
	}
}

// B55.6: killed at random moments, several times in a row.
func TestB55KilledAtRandomMoments(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Log("seed", seed)
	r := rand.New(rand.NewSource(seed))
	for round := 0; round < 50; round++ {
		server := &keeping{}
		client, _ := quitting(t, server.ServeHTTP)
		want := offlineHours(t)
		for kill := 0; kill < 4 && api.HasOfflineData(); kill++ {
			child := moveChild(t)
			done := make(chan bool)
			go func() { _ = child.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(time.Duration(r.Intn(40_000)) * time.Microsecond):
				_ = child.Process.Kill()
				<-done
			}
		}
		if _, err := moveOfflineData(client); err != nil {
			t.Fatal(err)
		}
		if got := server.held(); got != want {
			t.Errorf("round %d: the server holds %s, want %s", round, got, want)
		}
		if api.HasOfflineData() {
			t.Errorf("round %d: the offline file is still there", round)
		}
	}
}

// B55 (from F17's review): a window in offline use was killed after another one
// moved the offline hours. At the next start while signed in its run moves to
// the account, on the subject of the name the moved file had; a run of a
// subject that file does not have stays where it is.
func TestB55LeftoverRunWithoutAnOfflineFile(t *testing.T) {
	server := &keeping{}
	client, _ := quitting(t, server.ServeHTTP)
	offlineHours(t)
	if _, err := moveOfflineData(client); err != nil {
		t.Fatal(err)
	}
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	moved, _ := filepath.Glob(filepath.Join(dir, "offline-uploaded-*.json"))
	if len(moved) != 1 {
		t.Fatalf("moved files %v", moved)
	}
	data, err := os.ReadFile(moved[0])
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Habits []struct{ ID int } }
	if err := json.Unmarshal(data, &file); err != nil || len(file.Habits) != 1 {
		t.Fatalf("%v: %s", err, data)
	}
	runs := filepath.Join(dir, "runs", "offline")
	if err := os.MkdirAll(runs, 0700); err != nil {
		t.Fatal(err)
	}
	note := func(name string, habit, elapsed, hoursAgo int) string {
		at := time.Now().Add(-time.Duration(hoursAgo) * time.Hour)
		data, err := json.Marshal(api.RunNote{Version: 1, PlannedMinutes: 25, Elapsed: elapsed, State: "running",
			Parts: []api.RunPart{{HabitID: habit, Start: at}}, UpdatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(runs, name+".json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	unknown := note("1-0000", 999, 700, 20)
	note("2-0000", file.Habits[0].ID, 900, 10)
	for range 2 { // the second start adds nothing
		if _, err := moveOfflineData(client); err != nil {
			t.Fatal(err)
		}
		if got, want := server.held(), "[600 601 602 900 read write]"; got != want {
			t.Errorf("the server holds %s, want %s", got, want)
		}
		if len(server.habits) != 1 {
			t.Errorf("subjects %v", server.habits)
		}
		if left, _ := filepath.Glob(filepath.Join(runs, "*.json")); len(left) != 1 || left[0] != unknown {
			t.Errorf("notes left %v, want %s", left, unknown)
		}
		if api.HasOfflineData() {
			t.Error("an offline file is left")
		}
	}
}
