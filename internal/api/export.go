package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
)

// Everything tpom holds about a person, in files that open without tpom. All
// of it is read first, then written to a folder that gets its real name last:
// a folder called tpom-export-<date> is always complete.

// exportVersion is raised when the layout of tpom-data.json changes.
const exportVersion = 1

// exportPage is the most rows the server returns per request.
const exportPage = 1000

// exportData is tpom-data.json.
type exportData struct {
	Format     string         `json:"format"`
	Version    int            `json:"format_version"`
	ExportedAt time.Time      `json:"exported_at"`
	TimeZone   string         `json:"time_zone"` // of the times in the CSV files
	Account    *accountExport `json:"account"`   // null in offline use
	Computer   computerExport `json:"this_computer"`
	// Unreadable are the files on this computer that could not be read, with
	// what became of them.
	Unreadable []string `json:"unreadable_files"`
}

// accountExport holds the rows as the server has them, so a column added later
// is exported too.
type accountExport struct {
	User          accountUser       `json:"user"`
	Settings      []json.RawMessage `json:"user_settings"`
	Habits        []json.RawMessage `json:"habits"`
	Sessions      []json.RawMessage `json:"sessions"`
	Todos         []json.RawMessage `json:"todos"`
	GroupMembers  []json.RawMessage `json:"group_members"`
	GroupsCreated []json.RawMessage `json:"groups_created"`
	LiveState     []json.RawMessage `json:"live_state"`
	LiveStatus    []json.RawMessage `json:"live_status"`
}

type accountUser struct {
	ID           string     `json:"id"`
	Email        string     `json:"email"`
	CreatedAt    time.Time  `json:"created_at"`
	LastSignInAt *time.Time `json:"last_sign_in_at"`
}

// computerExport is what only this computer has.
type computerExport struct {
	Waiting []json.RawMessage `json:"waiting_sessions"`
	Refused []refusedRow      `json:"refused_sessions"`
	Runs    []localFile       `json:"saved_runs"`
	Offline *offlineData      `json:"offline"`
	OldDB   *store.Dump       `json:"old_database"`
}

// localFile is a JSON file of tpom as it is.
type localFile struct {
	File string          `json:"file"`
	Data json.RawMessage `json:"data"`
}

// The rows of the CSV files.
type (
	exportSession struct {
		apiSession
		subject, stored string
	}
	exportHabit struct {
		apiHabit
		CreatedAt time.Time `json:"created_at"`
		stored    string
	}
	exportTodo struct {
		apiTodo
		stored string
	}
)

// Where a row of the CSV files is kept.
const (
	inAccount  = "account"
	onComputer = "this computer"
)

// exporter collects the data on its way to the files.
type exporter struct {
	data     exportData
	zone     *time.Location
	sessions []exportSession
	habits   []exportHabit
	todos    []exportTodo
	aside    []exportFile // see setAside
}

// setAside puts a file that cannot be understood in the export as it is, and
// notes its name, so that it does not stop the rest.
func (e *exporter) setAside(path string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	name, note := filepath.Base(path), "copied as it is"
	if err != nil {
		note = "not copied: " + withoutPath(err).Error()
	} else {
		e.aside = append(e.aside, exportFile{name, data})
	}
	e.data.Unreadable = append(e.data.Unreadable, name+" ("+note+")")
}

// Exported is what an export made.
type Exported struct {
	Path       string // of the folder
	Unreadable []string
}

// Warning says what is missing from the export; "" when it is complete.
func (x Exported) Warning() string {
	if len(x.Unreadable) == 0 {
		return ""
	}
	return "Not complete. tpom could not read: " + strings.Join(x.Unreadable, ", ")
}

// errExportOffline means the account could not be read for lack of a connection.
var errExportOffline = errors.New("a full export needs an internet connection. Nothing was written")

// Export writes all data of this person to a new folder in the folder dir ("":
// the home folder). On an error nothing is left behind.
func (c *Client) Export(dir string) (Exported, error) {
	var err error
	if dir == "" {
		dir, err = os.UserHomeDir()
	} else {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		return Exported{}, err
	}
	now := time.Now()
	e := exporter{zone: time.Local, data: exportData{Format: "tpom-export", Version: exportVersion, ExportedAt: now.UTC()}}
	if err := c.collect(&e); err != nil {
		return Exported{}, exportError(err)
	}
	files, err := e.files(listSeparator())
	if err != nil {
		return Exported{}, err
	}
	path, err := writeExport(dir, "tpom-export-"+now.Format("2006-01-02"), append(files, e.aside...))
	return Exported{path, e.data.Unreadable}, err
}

// exportError says in plain words why the account could not be read.
func exportError(err error) error {
	var apiErr *APIError
	var netErr net.Error
	switch {
	case errors.As(err, &apiErr) && apiErr.Status >= 500:
		return fmt.Errorf("the server has a problem (error %d). Nothing was written", apiErr.Status)
	case errors.Is(err, errNoConnection), errors.As(err, &netErr), errors.Is(err, io.ErrUnexpectedEOF):
		return errExportOffline
	}
	return rpcError(err)
}

func (c *Client) collect(e *exporter) error {
	folder, err := DataDir()
	if err != nil {
		return err
	}
	here := &e.data.Computer
	if c.local == nil {
		if err := c.collectAccount(e); err != nil {
			return err
		}
		for _, kind := range []string{"pending", "refused"} {
			for _, path := range e.matching(folder, kind+"_sessions_"+c.userID+".damaged-*.json") {
				e.setAside(path)
			}
		}
	}
	// Signed in, there is an offline file too while it could not be moved to
	// the account.
	if HasOfflineData() {
		if err := e.collectOffline(c.local); err != nil {
			if c.local != nil {
				return err // there is nothing else to export
			}
			e.setAside(filepath.Join(folder, offlineFile))
		}
	}
	for _, user := range []string{c.userID, "offline"} {
		if user == "" {
			continue
		}
		for _, path := range e.matching(filepath.Join(folder, "runs", user), "*.json") {
			data, err := os.ReadFile(path)
			if err == nil && json.Valid(data) {
				here.Runs = append(here.Runs, localFile{filepath.Base(path), data})
			} else {
				e.setAside(path) // nothing, if it has just been saved
			}
		}
	}
	old := filepath.Join(folder, "pomo.db")
	if here.OldDB, err = store.ReadDump(old); err != nil {
		here.OldDB = nil
		e.setAside(old)
		e.setAside(old + "-wal") // its newest rows, if they are not in it yet
	}
	e.data.TimeZone = e.zoneName()
	return nil
}

// collectAccount reads the account, and the sessions that wait to be sent to
// it. Nothing is sent meanwhile, so none is missed or counted twice.
func (c *Client) collectAccount(e *exporter) error {
	unlock, err := c.lockSending(true)
	if err != nil {
		return err
	}
	defer unlock()

	a := &accountExport{}
	data, err := c.doRequest("GET", "/auth/v1/user", nil, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &a.User); err != nil {
		return fmt.Errorf("decoding the account: %w", err)
	}
	for _, t := range []struct {
		into                    *[]json.RawMessage
		table, owner, key, cols string
	}{
		// Subjects after sessions, so that a session's subject is there.
		{&a.Sessions, "sessions", "user_id", "id", "*"},
		{&a.Habits, "habits", "user_id", "id", "*"},
		{&a.Todos, "todos", "user_id", "id", "*"},
		{&a.Settings, "user_settings", "user_id", "user_id", "*"},
		// Not the join code, which opens other people's data, nor who made it.
		{&a.GroupMembers, "group_members", "user_id", "group_id", "*,group:groups(id,name,public_slug,created_at)"},
		{&a.GroupsCreated, "groups", "created_by", "id", "id,name,public_slug,created_at"},
		{&a.LiveState, "live_state", "user_id", "user_id", "*"},
		{&a.LiveStatus, "live_status", "user_id", "user_id", "*"},
	} {
		if *t.into, err = c.readTable(t.table, t.owner, t.key, t.cols); err != nil {
			return err
		}
	}
	e.data.Account = a

	settings, err := decodeRows[Profile](a.Settings)
	if err != nil {
		return err
	}
	if len(settings) > 0 {
		e.useZone(settings[0].Timezone)
	}
	habits, err := decodeRows[exportHabit](a.Habits)
	if err != nil {
		return err
	}
	names := map[int]string{}
	for _, h := range habits {
		names[h.ID] = h.Name
		h.stored = inAccount
		e.habits = append(e.habits, h)
	}
	todos, err := decodeRows[apiTodo](a.Todos)
	if err != nil {
		return err
	}
	for _, t := range todos {
		e.todos = append(e.todos, exportTodo{t, inAccount})
	}
	sessions, err := decodeRows[apiSession](a.Sessions)
	if err != nil {
		return err
	}
	// The same session has the same length too; another one that began in the
	// same second is exported as well.
	type key struct {
		slot
		seconds int
	}
	saved := map[key]bool{}
	for _, s := range sessions {
		saved[key{slot{strconv.Itoa(s.HabitID), s.StartTime.Unix()}, s.ActualSeconds}] = true
		e.sessions = append(e.sessions, exportSession{s, names[s.HabitID], inAccount})
	}

	// A waiting session can be in the account already, when the reply to it
	// was lost.
	addWaiting := func(row map[string]interface{}, stored string) (raw json.RawMessage, err error) {
		k := key{slotOf(row), toInt(row["actual_seconds"])}
		if saved[k] {
			return nil, nil
		}
		saved[k] = true
		if raw, err = json.Marshal(row); err != nil {
			return nil, err
		}
		var s apiSession
		if err := json.Unmarshal(raw, &s); err != nil {
			return raw, err
		}
		e.sessions = append(e.sessions, exportSession{s, names[s.HabitID], stored})
		return raw, nil
	}
	here := &e.data.Computer
	var badQueue, badRefused bool
	err = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		for _, row := range rows {
			raw, err := addWaiting(row, onComputer+", waiting to be sent")
			badQueue = badQueue || err != nil
			if raw != nil {
				here.Waiting = append(here.Waiting, raw)
			}
		}
		refused, err := readRefused(c.userID)
		badRefused = err != nil
		for _, r := range refused {
			raw, err := addWaiting(r.Row, onComputer+", refused by the server: "+r.Reason)
			badRefused = badRefused || err != nil
			if raw != nil {
				here.Refused = append(here.Refused, r)
			}
		}
		return nil
	})
	// These paths fail only without an account.
	queue, _ := outboxPath(c.userID)
	refused, _ := refusedPath(c.userID)
	if badQueue || err != nil {
		e.setAside(queue)
	}
	if badRefused || err != nil {
		e.setAside(refused)
	}
	return nil
}

// readTable reads all of this person's rows, page by page in the order of key,
// and checks their number against the server's own count.
func (c *Client) readTable(table, owner, key, cols string) ([]json.RawMessage, error) {
	var rows []json.RawMessage
	var count int
	// Rows added or removed on another device meanwhile: read them again.
	for try := 0; try < 3; try++ {
		rows, count = []json.RawMessage{}, -1
		after := ""
		for count < 0 || len(rows) < count {
			path := fmt.Sprintf("/rest/v1/%s?select=%s&%s=eq.%s&order=%s&limit=%d%s", table, cols, owner, c.userID, key, exportPage, after)
			data, header, err := c.doRequestHeader("GET", path, nil, map[string]string{"Prefer": "count=exact"})
			if err != nil {
				return nil, err
			}
			if count < 0 { // "0-999/2612", or "*/0"
				_, total, _ := strings.Cut(header.Get("Content-Range"), "/")
				if count, err = strconv.Atoi(total); err != nil {
					return nil, fmt.Errorf("the server did not say how many %s there are", table)
				}
			}
			var page []json.RawMessage
			if err := json.Unmarshal(data, &page); err != nil {
				return nil, fmt.Errorf("decoding %s: %w", table, err)
			}
			if len(page) == 0 {
				break
			}
			rows = append(rows, page...)
			var last map[string]json.RawMessage
			if err := json.Unmarshal(page[len(page)-1], &last); err != nil {
				return nil, fmt.Errorf("decoding %s: %w", table, err)
			}
			after = "&" + key + "=gt." + strings.Trim(string(last[key]), `"`)
		}
		if len(rows) == count {
			return rows, nil
		}
	}
	return nil, fmt.Errorf("the server counts %d %s but sent %d. Nothing was written; try again", count, table, len(rows))
}

func decodeRows[T any](rows []json.RawMessage) ([]T, error) {
	out := make([]T, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal(row, &out[i]); err != nil {
			return nil, fmt.Errorf("decoding the server's reply: %w", err)
		}
	}
	return out, nil
}

// collectOffline adds the offline file. s is the store of an offline client,
// nil when signed in.
func (e *exporter) collectOffline(s *offlineStore) error {
	if s == nil {
		path, err := offlinePath()
		if err != nil {
			return err
		}
		s = &offlineStore{path: path}
	}
	return s.view(func(d *offlineData) error {
		e.data.Computer.Offline = d
		if e.data.Account == nil {
			e.useZone(d.Profile.Timezone)
		}
		for _, h := range d.Habits {
			e.habits = append(e.habits, exportHabit{apiHabit: h, stored: onComputer})
		}
		for _, se := range d.Sessions {
			subject := ""
			if h := d.habit(se.HabitID); h != nil {
				subject = h.Name
			}
			e.sessions = append(e.sessions, exportSession{se, subject, onComputer})
		}
		for _, t := range d.Todos {
			e.todos = append(e.todos, exportTodo{t, onComputer})
		}
		return nil
	})
}

// useZone writes the times in the person's own time zone, or else in this
// computer's.
func (e *exporter) useZone(name string) {
	if zone, err := time.LoadLocation(name); err == nil && name != "" {
		e.zone = zone
	}
}

func (e *exporter) zoneName() string {
	if e.zone == time.Local {
		return "this computer's"
	}
	return e.zone.String()
}

// matching returns the files in dir whose names match pattern.
func (e *exporter) matching(dir, pattern string) (paths []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		e.setAside(dir) // nothing, if there is no such folder
	}
	for _, entry := range entries {
		if ok, _ := filepath.Match(pattern, entry.Name()); ok {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths
}

// --- the files ---

type exportFile struct {
	name string
	data []byte
}

func (e *exporter) files(sep rune) ([]exportFile, error) {
	var all bytes.Buffer
	enc := json.NewEncoder(&all)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e.data); err != nil {
		return nil, err
	}

	slices.SortStableFunc(e.sessions, func(a, b exportSession) int { return a.StartTime.Compare(b.StartTime) })
	sessions := [][]string{{"subject", "start", "start_utc_offset", "end", "end_utc_offset", "time_zone",
		"length", "length_seconds", "planned_length", "overtime", "completed", "stored"}}
	for _, s := range e.sessions {
		start := s.StartTime.In(e.zone)
		end := start.Add(time.Duration(s.ActualSeconds) * time.Second)
		sessions = append(sessions, []string{s.subject, e.clock(start), start.Format("UTC-07:00"), e.clock(end), end.Format("UTC-07:00"),
			e.zoneName(), hms(s.ActualSeconds), strconv.Itoa(s.ActualSeconds), hms(s.PlannedMinutes * 60), hms(s.OvertimeSeconds),
			yesNo(s.Completed), s.stored})
	}
	habits := [][]string{{"subject", "color", "archived", "counts_for_streak", "created", "time_zone", "stored"}}
	for _, h := range e.habits {
		habits = append(habits, []string{h.Name, h.Color, yesNo(h.Archived), yesNo(h.CountsForStreak), e.clock(h.CreatedAt), e.zoneName(), h.stored})
	}
	todos := [][]string{{"date", "todo", "completed", "created", "completed_at", "time_zone", "stored"}}
	for _, t := range e.todos {
		done := ""
		if t.CompletedAt != nil {
			done = e.clock(*t.CompletedAt)
		}
		todos = append(todos, []string{t.EffectiveDate, t.Text, yesNo(t.Completed), e.clock(t.CreatedAt), done, e.zoneName(), t.stored})
	}

	files := []exportFile{{"tpom-data.json", all.Bytes()}}
	for _, f := range []struct {
		name string
		rows [][]string
	}{{"sessions.csv", sessions}, {"subjects.csv", habits}, {"todos.csv", todos}} {
		data, err := csvFile(f.rows, sep)
		if err != nil {
			return nil, err
		}
		files = append(files, exportFile{f.name, data})
	}
	return files, nil
}

// csvFile is a CSV file that Excel opens by a double click: with a byte order
// mark, or it does not read UTF-8, and no value that it would run as a formula.
func csvFile(rows [][]string, sep rune) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.Comma = sep
	for _, row := range rows {
		for i, v := range row {
			if v != "" && strings.Contains("=+-@\t\r\n", v[:1]) {
				row[i] = "'" + v
			}
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// clock is a time as every Excel reads it; "" when it is not known.
func (e *exporter) clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(e.zone).Format("2006-01-02 15:04:05")
}

func hms(seconds int) string {
	return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// writeExport writes the files to a new folder name in dir, with a number
// behind it if that exists. Until all are on disk it is called unfinished.
func writeExport(dir, name string, files []exportFile) (path string, err error) {
	tmp, err := os.MkdirTemp(dir, "tpom-export-unfinished-*")
	if err != nil {
		return "", cannotWrite(dir, err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	for _, f := range files {
		if err := writeFileAtomic(filepath.Join(tmp, f.name), f.data, true); err != nil {
			return "", cannotWrite(dir, err)
		}
	}
	for n := 1; ; n++ {
		path = filepath.Join(dir, name)
		if n > 1 {
			path += "-" + strconv.Itoa(n)
		}
		if _, err := os.Lstat(path); err == nil {
			continue
		}
		err := renameFile(tmp, path)
		if errors.Is(err, fs.ErrExist) {
			continue // made just now by another window
		}
		if err != nil {
			return "", cannotWrite(dir, err)
		}
		return path, nil
	}
}

func cannotWrite(dir string, err error) error {
	return fmt.Errorf("cannot write in %s: %w", dir, withoutPath(err))
}

func withoutPath(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
