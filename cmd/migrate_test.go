package cmd

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
)

// migrateServer is an account like PostgREST shows it: at most 5 rows a
// request. It can refuse a session, or store it and lose the reply.
type migrateServer struct {
	mu               sync.Mutex
	habits, sessions []map[string]any
	refuse, lose     func() bool
}

func (s *migrateServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := &s.habits
	if r.URL.Path == "/rest/v1/sessions" {
		rows = &s.sessions
	}
	if r.Method == "POST" {
		if rows == &s.sessions && s.refuse() {
			w.WriteHeader(503)
			return
		}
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

// However often tpom migrate runs, and whichever requests are refused and
// replies are lost, each local session is in the account once.
func TestMigrateStoresEverySessionOnce(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Log("seed", seed)
	rnd := rand.New(rand.NewSource(seed))
	for round := range 25 {
		run := 0
		s := &migrateServer{
			refuse: func() bool { return run < 2 && rnd.Intn(4) == 0 },
			lose:   func() bool { return rnd.Intn(4) == 0 },
		}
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
			// Sessions can have the same start, also with the same subject and length.
			start = start.Add(time.Duration(rnd.Intn(2)) * time.Hour)
			h, secs := habits[rnd.Intn(2)], 60*(1+rnd.Intn(3))
			if err := old.CreateManualSession(h.ID, start, start.Add(time.Duration(secs)*time.Second), secs); err != nil {
				t.Fatal(err)
			}
			want = append(want, fmt.Sprint(h.Name, start.Unix(), " ", secs))
		}
		old.Close()

		for ; run < 3; run++ {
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

		// A session whose length was changed in the account is still there.
		s.sessions[rnd.Intn(len(want))]["actual_seconds"] = 1
		if err := migrateCmd.RunE(migrateCmd, nil); err != nil {
			t.Fatal(err)
		}
		if len(s.sessions) != len(want) {
			t.Fatalf("round %d: %d sessions after a changed length, want %d", round, len(s.sessions), len(want))
		}
	}
}

func TestMigrateUploadsMoreThan10000Sessions(t *testing.T) {
	never := func() bool { return false }
	s := &migrateServer{refuse: never, lose: never}
	quitting(t, s.ServeHTTP)
	old, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	db, err := sql.Open("sqlite", filepath.Join(os.Getenv("HOME"), ".pomo", "pomo.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10001)
		INSERT INTO sessions (habit_id, start_time, end_time, planned_minutes, actual_seconds, completed)
		SELECT 1, datetime('2022-01-01', i || ' hours'), datetime('2022-01-01', i || ' hours'), 25, 1500, 1 FROM n`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateCmd.RunE(migrateCmd, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.sessions) != 10001 {
		t.Fatalf("%d sessions in the account, want 10001", len(s.sessions))
	}
}
