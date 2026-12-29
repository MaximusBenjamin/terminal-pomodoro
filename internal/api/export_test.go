package api

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// exportServer answers like PostgREST: at most 1,000 rows a request, in the
// order asked for, and the full count in Content-Range.
type exportServer struct {
	t      *testing.T
	tables map[string][]map[string]any
	// before is called with the number of each request for sessions; true
	// means it has answered.
	before   func(n int, w http.ResponseWriter) bool
	sessions int
}

func (s *exportServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		s.t.Errorf("an export only reads: %s %s", r.Method, r.URL)
	}
	if r.URL.Path == "/auth/v1/user" {
		fmt.Fprint(w, `{"id":"user-a","email":"a@example.com","created_at":"2026-01-02T03:04:05Z","role":"authenticated"}`)
		return
	}
	table, q := strings.TrimPrefix(r.URL.Path, "/rest/v1/"), r.URL.Query()
	owner := "user_id"
	if table == "groups" {
		owner = "created_by"
	}
	if q.Get(owner) != "eq.user-a" {
		s.t.Errorf("%s is not limited to this person: %s", table, r.URL)
	}
	if table == "sessions" {
		s.sessions++
		if s.before != nil && s.before(s.sessions, w) {
			return
		}
	}
	rows, key := s.tables[table], q.Get("order")
	if after, ok := strings.CutPrefix(q.Get(key), "gt."); ok {
		n, _ := strconv.Atoi(after)
		rows = rows[slices.IndexFunc(append(rows, map[string]any{"id": n + 1}), func(r map[string]any) bool { return r["id"].(int) > n }):]
	}
	total := len(rows)
	limit, _ := strconv.Atoi(q.Get("limit"))
	rows = rows[:min(len(rows), limit, 1000)]
	w.Header().Set("Content-Range", fmt.Sprintf("0-%d/%d", len(rows)-1, total))
	if rows == nil {
		rows = []map[string]any{}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(rows)
}

const oddName = "Größe, \"π\"\nline two 📚"

// exportClient is signed in to a server with 2,600 sessions and one of
// everything else.
func exportClient(t *testing.T) (*Client, *exportServer, string) {
	t.Helper()
	home := testhome.New(t)
	s := &exportServer{t: t, tables: map[string][]map[string]any{
		"habits": {
			{"id": 1, "name": oddName, "color": "#fff", "archived": false, "counts_for_streak": true, "created_at": "2026-01-02T03:04:05Z"},
			{"id": 2, "name": "=1+1", "color": "#000", "archived": true, "counts_for_streak": false, "created_at": "2026-01-02T03:04:05Z"},
		},
		"todos":         {{"id": 1, "text": "@home, <read>", "completed": true, "effective_date": "2026-02-03", "created_at": "2026-02-03T10:00:00Z", "completed_at": "2026-02-03T11:00:00Z"}},
		"user_settings": {{"user_id": "user-a", "timezone": "Europe/Amsterdam", "a_later_column": 7}},
	}}
	start := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	for i := range 2600 {
		s.tables["sessions"] = append(s.tables["sessions"], map[string]any{"id": i + 1, "habit_id": i%2 + 1, "planned_minutes": 25,
			"actual_seconds": 1500 + i%7, "overtime_seconds": i % 7, "completed": true, "start_time": start.Add(time.Duration(i) * time.Hour)})
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "test-key")
	token := "secret." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := SaveAuth(AuthToken{AccessToken: token, Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	return c, s, home
}

func readCSV(t *testing.T, path string) []map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bom := make([]byte, 3)
	if _, err := f.Read(bom); err != nil || string(bom) != "\ufeff" {
		t.Errorf("%s does not start with a byte order mark", path)
	}
	r := csv.NewReader(f)
	r.Comma = listSeparator()
	all, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]string
	for _, values := range all[1:] {
		row := map[string]string{}
		for i, name := range all[0] {
			row[name] = values[i]
		}
		rows = append(rows, row)
	}
	return rows
}

func readExport(t *testing.T, dir string) (d exportData, text string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "tpom-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return d, string(data)
}

// exports are the names in dir that an export made.
func exports(t *testing.T, dir string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tpom-export") {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestExportHoldsEverything(t *testing.T) {
	c, s, home := exportClient(t)
	add := func(start string, secs int) {
		s.tables["sessions"] = append(s.tables["sessions"], map[string]any{"id": len(s.tables["sessions"]) + 1, "habit_id": 1,
			"planned_minutes": 50, "actual_seconds": secs, "overtime_seconds": 0, "completed": false, "start_time": start})
	}
	add("2026-06-30T21:30:00Z", 3600)    // past midnight in Amsterdam
	add("2026-10-25T00:30:00Z", 45*60)   // the clock goes back meanwhile
	add("2026-03-29T00:30:00Z", 45*60+5) // and forward
	lost := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	waiting := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	keep(t, c, NewSession{1, 50, 45 * 60, 0, false, lost}, // sent, but the reply was lost
		NewSession{2, 25, 600, 0, false, waiting}, NewSession{1, 25, 700, 0, false, waiting})
	if _, err := c.refuse(NewSession{1, 25, 700, 0, false, waiting}.row(), "too long"); err != nil {
		t.Fatal(err)
	}
	run := c.NewRun(waiting)
	run.Note.Parts = []RunPart{{HabitID: 1}}
	if err := run.Write(false); err != nil {
		t.Fatal(err)
	}
	defer run.Remove()

	made, err := c.Export("")
	if err != nil {
		t.Fatal(err)
	}
	path := made.Path
	if want := filepath.Join(home, "tpom-export-"+time.Now().Format("2006-01-02")); path != want {
		t.Errorf("path %q, want %q", path, want)
	}

	rows := readCSV(t, filepath.Join(path, "sessions.csv"))
	want, got := 600+700, 0
	for _, r := range s.tables["sessions"] {
		want += r["actual_seconds"].(int)
	}
	find := map[string]map[string]string{}
	for _, r := range rows {
		n, _ := strconv.Atoi(r["length_seconds"])
		got += n
		find[r["start"]+r["stored"]] = r
	}
	if len(rows) != 2603+2 || got != want {
		t.Errorf("%d sessions of %d seconds, want 2605 of %d", len(rows), got, want)
	}
	for key, want := range map[string][]string{
		"2026-06-30 23:30:00account":                                        {oddName, "UTC+02:00", "2026-07-01 00:30:00", "UTC+02:00", "1:00:00"},
		"2026-10-25 02:30:00account":                                        {oddName, "UTC+02:00", "2026-10-25 02:15:00", "UTC+01:00", "0:45:00"},
		"2026-03-29 01:30:00account":                                        {oddName, "UTC+01:00", "2026-03-29 03:15:05", "UTC+02:00", "0:45:05"},
		"2026-12-01 09:00:00this computer, waiting to be sent":              {"'=1+1", "UTC+01:00", "2026-12-01 09:10:00", "UTC+01:00", "0:10:00"},
		"2026-12-01 09:00:00this computer, refused by the server: too long": {oddName, "UTC+01:00", "2026-12-01 09:11:40", "UTC+01:00", "0:11:40"},
	} {
		r := find[key]
		if got := []string{r["subject"], r["start_utc_offset"], r["end"], r["end_utc_offset"], r["length"]}; !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", key, got, want)
		}
	}
	if r := readCSV(t, filepath.Join(path, "subjects.csv")); len(r) != 2 || r[1]["subject"] != "'=1+1" || r[1]["archived"] != "yes" {
		t.Errorf("subjects %q", r)
	}
	if r := readCSV(t, filepath.Join(path, "todos.csv")); len(r) != 1 || r[0]["todo"] != "'@home, <read>" || r[0]["completed_at"] != "2026-02-03 12:00:00" {
		t.Errorf("todos %q", r)
	}

	d, text := readExport(t, path)
	if len(d.Account.Sessions) != 2603 || len(d.Computer.Waiting) != 1 || len(d.Computer.Refused) != 1 ||
		len(d.Computer.Runs) != 1 || d.Unreadable != nil {
		t.Errorf("tpom-data.json: %d sessions, this computer %+v", len(d.Account.Sessions), d.Computer)
	}
	if d.Account.User.Email != "a@example.com" || d.Account.User.CreatedAt.IsZero() || d.TimeZone != "Europe/Amsterdam" {
		t.Errorf("account %+v in %s", d.Account.User, d.TimeZone)
	}
	if !strings.Contains(text, "a_later_column") || !strings.Contains(text, "@home, <read>") {
		t.Error("tpom-data.json does not hold the rows as they are")
	}
	if strings.Contains(text, "secret.") || strings.Contains(text, "token") {
		t.Error("tpom-data.json holds the sign-in")
	}
}

func TestExportNeverOverwrites(t *testing.T) {
	c, _, home := exportClient(t)
	first, err := c.Export("")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := readExport(t, first.Path)
	if second, err := c.Export(home); err != nil || second.Path != first.Path+"-2" {
		t.Fatalf("second export %q, %v", second.Path, err)
	}
	if after, _ := readExport(t, first.Path); !after.ExportedAt.Equal(before.ExportedAt) {
		t.Error("the first export changed")
	}
}

func TestExportAllOrNothing(t *testing.T) {
	for name, test := range map[string]struct {
		before func(n int, w http.ResponseWriter) bool
		want   string // in the error; "" when the export works
	}{
		"an error halfway": {func(n int, w http.ResponseWriter) bool {
			if n == 2 {
				w.WriteHeader(502)
			}
			return n == 2
		}, "error 502"},
		"the connection gone halfway": {func(n int, w http.ResponseWriter) bool {
			if n >= 3 { // a request on a dead connection is sent again
				panic(http.ErrAbortHandler)
			}
			return false
		}, "internet connection"},
		"always too few rows": {func(n int, w http.ResponseWriter) bool {
			w.Header().Set("Content-Range", "0-0/3")
			fmt.Fprint(w, map[bool]string{true: `[{"id":1}]`, false: `[]`}[n%2 == 1])
			return true
		}, "counts 3 sessions but sent 1"},
		"too few rows once": {func(n int, w http.ResponseWriter) bool {
			if n == 1 {
				w.Header().Set("Content-Range", "*/3")
				fmt.Fprint(w, `[]`)
			}
			return n == 1
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c, s, home := exportClient(t)
			s.before = test.before
			made, err := c.Export("")
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if d, _ := readExport(t, made.Path); len(d.Account.Sessions) != 2600 {
					t.Errorf("%d sessions", len(d.Account.Sessions))
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %v, want %q", err, test.want)
			}
			if left := exports(t, home); left != nil {
				t.Errorf("left behind: %q", left)
			}
		})
	}
}

func TestExportWithoutConnection(t *testing.T) {
	c, _, home := exportClient(t)
	c.baseURL = "http://127.0.0.1:1"
	if _, err := c.Export(""); !errors.Is(err, errExportOffline) {
		t.Errorf("error %v", err)
	}
	if left := exports(t, home); left != nil {
		t.Errorf("left behind: %q", left)
	}
}

func TestExportFolderCannotBeWritten(t *testing.T) {
	c, _, home := exportClient(t)
	if _, err := c.Export(filepath.Join(home, "missing")); err == nil || !strings.Contains(err.Error(), "cannot write in "+filepath.Join(home, "missing")) {
		t.Errorf("missing folder: %v", err)
	}
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no folder is closed to this user")
	}
	closed := filepath.Join(home, "closed")
	if err := os.Mkdir(closed, 0500); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Export(closed); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("closed folder: %v", err)
	}
	if left := exports(t, closed); left != nil {
		t.Errorf("left behind: %q", left)
	}
}

func TestExportOffline(t *testing.T) {
	offlineHome(t)
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, _ := c.AddHabit("+maths", "#fff")
	if err := c.KeepSessions([]NewSession{session(id, 600)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddTodo("read"); err != nil {
		t.Fatal(err)
	}
	if err := c.ArchiveHabit(id); err != nil {
		t.Fatal(err)
	}
	old, err := store.New() // from before there were accounts
	if err != nil {
		t.Fatal(err)
	}
	if err := old.CreateSession(1, 25, 1500, 0, true); err != nil {
		t.Fatal(err)
	}
	old.Close()

	made, err := c.Export("")
	if err != nil {
		t.Fatal(err)
	}
	path := made.Path
	r := readCSV(t, filepath.Join(path, "sessions.csv"))
	if len(r) != 1 || r[0]["subject"] != "'+maths" || r[0]["length"] != "0:10:00" || r[0]["stored"] != "this computer" {
		t.Errorf("sessions %q", r)
	}
	if r := readCSV(t, filepath.Join(path, "subjects.csv")); len(r) != 1 || r[0]["archived"] != "yes" || r[0]["created"] != "" {
		t.Errorf("subjects %q", r)
	}
	d, _ := readExport(t, path)
	if d.Account != nil || len(d.Computer.Offline.Todos) != 1 || len(d.Computer.OldDB.Sessions) != 1 ||
		strings.ContainsAny(d.Computer.OldDB.Sessions[0]["start_time"].(string), "TZ") {
		t.Errorf("tpom-data.json: %+v", d)
	}
}

// Whatever the text, a CSV reader gets it back, and Excel sees no formula.
func TestCSVFile(t *testing.T) {
	for _, sep := range []rune{',', ';'} {
		for _, text := range []string{oddName, "=1", "+1", "-1", "@a", "\t=1", "a;b", "a,b", "'=1", ""} {
			data, err := csvFile([][]string{{text, "end"}}, sep)
			if err != nil {
				t.Fatal(err)
			}
			r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")))
			r.Comma = sep
			row, err := r.Read()
			if err != nil || len(row) != 2 || strings.TrimPrefix(row[0], "'") != strings.TrimPrefix(text, "'") ||
				row[0] != "" && strings.Contains("=+-@\t", row[0][:1]) {
				t.Errorf("%q with %q became %q, %v", text, sep, row, err)
			}
		}
	}
}

// However many sessions there are, and whatever another device adds or removes
// between two pages: every session that was there all the time is exported
// once, none twice, and a waiting one only when it is not in the account.
func TestExportEverySessionOnce(t *testing.T) {
	c, s, _ := exportClient(t)
	all := s.tables["sessions"]
	for i := range 80 {
		rnd := rand.New(rand.NewSource(int64(i)))
		sizes := []int{0, 1, 999, 1000, 1001, 2000, 2001, 1 + rnd.Intn(2500)}
		rows := slices.Clone(all[:sizes[i%len(sizes)]])
		s.tables["sessions"], s.sessions = rows, 0
		always := map[int]bool{}
		for _, r := range rows {
			always[r["id"].(int)] = true
		}
		changes := rnd.Intn(3)
		s.before = func(n int, _ http.ResponseWriter) bool {
			if n == 1 || changes == 0 {
				return false
			}
			changes--
			now := slices.Clone(s.tables["sessions"])
			if at := rnd.Intn(len(now)); rnd.Intn(2) == 0 {
				delete(always, now[at]["id"].(int))
				now = slices.Delete(now, at, at+1)
			} else {
				now = append(now, all[len(all)-1-changes])
			}
			s.tables["sessions"] = now
			return false
		}
		waiting := []map[string]interface{}{NewSession{1, 25, 60, 0, false, time.Date(2026, 12, 1, 8, 0, i, 0, time.UTC)}.row()}
		if len(rows) > 0 { // and one the server has: the reply was lost
			first := rows[0]
			waiting = append(waiting, NewSession{first["habit_id"].(int), 25, first["actual_seconds"].(int), 0, false, first["start_time"].(time.Time)}.row())
		}
		if err := writeOutbox(c.userID, waiting); err != nil {
			t.Fatal(err)
		}

		made, err := c.Export("")
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		d, _ := readExport(t, made.Path)
		sessions, err := decodeRows[apiSession](d.Account.Sessions)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int]bool{}
		for _, se := range sessions {
			if seen[se.ID] {
				t.Errorf("case %d: session %d twice", i, se.ID)
			}
			seen[se.ID] = true
		}
		for id := range always {
			if !seen[id] {
				t.Errorf("case %d: session %d of %d is missing", i, id, len(rows))
			}
		}
		// The first session may have been removed: then it waits after all.
		want := 1
		if len(rows) > 0 && !seen[1] {
			want = 2
		}
		if csv := readCSV(t, filepath.Join(made.Path, "sessions.csv")); len(d.Computer.Waiting) != want || len(csv) != len(sessions)+want {
			t.Errorf("case %d: %d waiting, want %d; %d lines for %d sessions", i, len(d.Computer.Waiting), want, len(csv), len(sessions))
		}
	}
}

// Two sessions with the same subject and start are two when their lengths
// differ.
func TestExportSameStart(t *testing.T) {
	c, s, _ := exportClient(t)
	start := s.tables["sessions"][0]["start_time"].(time.Time) // of 1,500 seconds
	if err := writeOutbox(c.userID, []map[string]interface{}{NewSession{1, 25, 4321, 0, false, start}.row()}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.refuse(NewSession{1, 25, 722, 0, false, start}.row(), "too long"); err != nil {
		t.Fatal(err)
	}
	made, err := c.Export("")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := readExport(t, made.Path)
	if n := len(readCSV(t, filepath.Join(made.Path, "sessions.csv"))); n != 2602 || len(d.Computer.Waiting) != 1 || len(d.Computer.Refused) != 1 {
		t.Errorf("%d sessions, %d waiting, %d refused", n, len(d.Computer.Waiting), len(d.Computer.Refused))
	}
}

// A damaged file on this computer does not stop the rest: it is in the export
// as it is, and the result names it.
func TestExportWithDamagedFile(t *testing.T) {
	row := `{"habit_id":1,"planned_minutes":25,"actual_seconds":60,"overtime_seconds":0,"completed":false,"start_time":"2026-12-01T08:00:00Z"}`
	for name, test := range map[string]struct {
		file, text string
		sessions   int
	}{
		"offline file":               {"offline.json", "{half", 2600},
		"empty offline file":         {"offline.json", "", 2600},
		"old database":               {"pomo.db", "not a database at all, really not", 2600},
		"empty old database":         {"pomo.db", "", 2600},
		"run note":                   {"runs/user-a/5-0000.json", "{half", 2600},
		"offline run note":           {"runs/offline/5-0000.json", "{half", 2600},
		"queue":                      {"pending_sessions_user-a.json", "[{half", 2600},
		"refused file":               {"refused_sessions_user-a.json", "[{half", 2600},
		"one session of the queue":   {"pending_sessions_user-a.json", `[{"start_time":"never"},` + row + `]`, 2601},
		"one session of the refused": {"refused_sessions_user-a.json", `[{"row":{"start_time":"never"}},{"row":` + row + `}]`, 2601},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, _ := exportClient(t)
			folder, _ := DataDir()
			path := filepath.Join(folder, filepath.FromSlash(test.file))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(test.text), 0600); err != nil {
				t.Fatal(err)
			}
			made, err := c.Export("")
			if err != nil {
				t.Fatal(err)
			}
			if n := len(readCSV(t, filepath.Join(made.Path, "sessions.csv"))); n != test.sessions {
				t.Errorf("%d sessions, want %d", n, test.sessions)
			}
			if len(made.Unreadable) != 1 {
				t.Fatalf("named %q", made.Unreadable)
			}
			// A damaged queue gets ".damaged-<date>" in its name when read.
			copied, ok := strings.CutSuffix(made.Unreadable[0], " (copied as it is)")
			stem, _, _ := strings.Cut(filepath.Base(path), ".")
			if !ok || !strings.HasPrefix(copied, stem+".") || !strings.Contains(made.Warning(), copied) {
				t.Errorf("named %q in %q", made.Unreadable, made.Warning())
			}
			if data, err := os.ReadFile(filepath.Join(made.Path, copied)); err != nil || string(data) != test.text {
				t.Errorf("the copy holds %q, %v", data, err)
			}
			if d, _ := readExport(t, made.Path); !slices.Equal(d.Unreadable, made.Unreadable) {
				t.Errorf("tpom-data.json names %q", d.Unreadable)
			}
		})
	}
}

// Without an account the offline file is all there is.
func TestExportOfflineDamaged(t *testing.T) {
	offlineHome(t)
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.local.path, []byte("{half"), 0600); err != nil {
		t.Fatal(err)
	}
	if made, err := c.Export(""); err == nil {
		t.Errorf("exported to %s", made.Path)
	}
}

// An export begins at the sign-in server, which answers 403 and not 401 to an
// old sign-in: it is renewed all the same.
func TestExportWithAnOldSignIn(t *testing.T) {
	c, s, _ := exportClient(t)
	renewed := "new." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/auth/v1/token":
			fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"r2"}`, renewed)
		case r.URL.Path == "/auth/v1/user" && r.Header.Get("Authorization") != "Bearer "+renewed:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"code":403,"error_code":"bad_jwt","msg":"invalid JWT: token is expired"}`)
		default:
			s.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(old.Close)
	t.Setenv(EnvSupabaseURL, old.URL) // the sign-in is renewed there too
	c.baseURL, c.refreshToken = old.URL, "r1"
	token, _ := c.tokens()
	if err := SaveAuth(AuthToken{AccessToken: token, RefreshToken: "r1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Export(t.TempDir()); err != nil {
		t.Error(err)
	}
}
