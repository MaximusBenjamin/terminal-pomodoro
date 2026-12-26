package cmd

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
)

// migrateServer is an account like PostgREST shows it: at most 5 rows a
// request. It can store a session and lose the reply.
type migrateServer struct {
	mu               sync.Mutex
	habits, sessions []map[string]any
	lose             func() bool
}

func (s *migrateServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := &s.habits
	if r.URL.Path == "/rest/v1/sessions" {
		rows = &s.sessions
	}
	if r.Method == "POST" {
		var row map[string]any
		_ = json.NewDecoder(r.Body).Decode(&row)
		row["id"] = len(*rows) + 1
		*rows = append(*rows, row)
		if rows == &s.sessions && s.lose() {
			w.WriteHeader(502)
			return
		}
		_ = json.NewEncoder(w).Encode([]any{row})
		return
	}
	after, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "gt."))
	found := []map[string]any{}
	for _, row := range *rows {
		if row["id"].(int) <= after || r.URL.Query().Get("archived") == "eq.false" && row["archived"] == true {
			continue
		}
		row = map[string]any{"id": row["id"], "name": row["name"], "habit_id": row["habit_id"],
			"start_time": row["start_time"], "actual_seconds": row["actual_seconds"]}
		if id, ok := row["habit_id"].(float64); ok {
			row["habits"] = s.habits[int(id)-1]
		}
		found = append(found, row)
	}
	w.Header().Set("Content-Range", fmt.Sprintf("*/%d", len(found)))
	_ = json.NewEncoder(w).Encode(found[:min(len(found), 5)])
}

// However often tpom migrate runs, and whichever replies are lost, each local
// session is in the account once.
func TestMigrateStoresEverySessionOnce(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Log("seed", seed)
	rnd := rand.New(rand.NewSource(seed))
	for round := range 25 {
		s := &migrateServer{lose: func() bool { return rnd.Intn(4) == 0 }}
		quitting(t, s.ServeHTTP) // an empty home, signed in
		old, err := store.New()  // with the default subjects
		if err != nil {
			t.Fatal(err)
		}
		habits, err := old.ListHabits()
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		start := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
		for range 1 + rnd.Intn(20) {
			// Two subjects can have the same start.
			start = start.Add(time.Duration(rnd.Intn(3)) * time.Hour)
			h, secs := habits[rnd.Intn(len(habits))], 60+rnd.Intn(3000)
			row := fmt.Sprint(h.Name, start.Unix())
			if slices.ContainsFunc(want, func(w string) bool { return strings.HasPrefix(w, row+" ") }) {
				continue
			}
			if err := old.CreateManualSession(h.ID, start, start.Add(time.Duration(secs)*time.Second), secs); err != nil {
				t.Fatal(err)
			}
			want = append(want, fmt.Sprint(row, " ", secs))
		}
		old.Close()

		for run := range 3 {
			if err := migrateCmd.RunE(migrateCmd, nil); err != nil {
				t.Fatal(err)
			}
			if run == 0 && rnd.Intn(2) == 0 { // archived in the app in between
				s.habits[rnd.Intn(len(s.habits))]["archived"] = true
			}
		}
		var got []string
		for _, row := range s.sessions {
			at, _ := time.Parse(time.RFC3339, row["start_time"].(string))
			got = append(got, fmt.Sprint(s.habits[int(row["habit_id"].(float64))-1]["name"], at.Unix(), " ", row["actual_seconds"]))
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("round %d: the account has %d sessions, want %d\n got %v\nwant %v", round, len(got), len(want), got, want)
		}
	}
}
