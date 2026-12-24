package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Offline use: someone who skips signing in keeps their subjects, sessions,
// todos and settings in one file on this computer (offline.json in DataDir).
// The Client then reads and writes that file instead of Supabase; the
// board and the live timer need an account and are not available. When they
// sign in later, UploadOffline adds everything to the account.

// ErrOffline is returned by what needs an account (the board).
var ErrOffline = errors.New("you are using tpom offline: sign in to use this")

const offlineFile = "offline.json"

// offlineData is the whole offline file.
type offlineData struct {
	NextID   int          `json:"next_id"`
	Profile  Profile      `json:"profile"`
	Habits   []apiHabit   `json:"habits"`
	Sessions []apiSession `json:"sessions"`
	Todos    []apiTodo    `json:"todos"`
}

// offlineStore reads and writes the offline file.
type offlineStore struct {
	path string
	mu   sync.Mutex
	// seen holds every subject this window has listed, by id, so that it can
	// still save on one after another window has moved the file to an account.
	seen map[int]apiHabit
}

// remember notes the subjects in d. Call it while holding mu.
func (s *offlineStore) remember(d offlineData) {
	if s.seen == nil {
		s.seen = map[int]apiHabit{}
	}
	for _, h := range d.Habits {
		s.seen[h.ID] = h
	}
}

func offlinePath() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, offlineFile), nil
}

// HasOfflineData reports whether this computer has an offline file: the
// person chose to use tpom without an account, and has not uploaded it yet.
func HasOfflineData() bool {
	p, err := offlinePath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// NewOfflineClient returns a client that keeps everything in the offline file,
// creating the file if needed. A file that cannot be read is left as it is and
// reported as a *DamagedFileError.
func NewOfflineClient() (*Client, error) {
	p, err := offlinePath()
	if err != nil {
		return nil, err
	}
	s := &offlineStore{path: p}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		if err := s.write(offlineData{NextID: 1, Profile: Profile{DailyGoalMinutes: 240}}); err != nil {
			return nil, err
		}
	} else {
		d, err := s.read()
		if err != nil {
			return nil, err
		}
		s.remember(d)
	}
	return &Client{local: s}, nil
}

// Offline reports whether the client works from the offline file.
func (c *Client) Offline() bool { return c.local != nil }

func (s *offlineStore) read() (offlineData, error) {
	var d offlineData
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return offlineData{NextID: 1}, nil
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return d, &DamagedFileError{Path: s.path, Err: err}
	}
	if d.NextID < 1 {
		d.NextID = 1
	}
	return d, nil
}

// write replaces the file in one step, so a crash never leaves half of it.
func (s *offlineStore) write(d offlineData) error {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, data, true)
}

// lock keeps every other window, and everything else in this one, from changing
// the offline file until unlock is called.
func (s *offlineStore) lock() (unlock func(), err error) {
	s.mu.Lock()
	l, err := lockFile(lockPath(s.path, ".lock"))
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return func() {
		l.Unlock()
		s.mu.Unlock()
	}, nil
}

// view runs fn on the current data.
func (s *offlineStore) view(fn func(d *offlineData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.read()
	if err != nil {
		return err
	}
	return fn(&d)
}

// update runs fn on the data and saves it when fn succeeds.
func (s *offlineStore) update(fn func(d *offlineData) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.read()
	if err != nil {
		return err
	}
	if err := fn(&d); err != nil {
		return err
	}
	return s.write(d)
}

func (d *offlineData) newID() int {
	id := d.NextID
	d.NextID++
	return id
}

func (h apiHabit) toCommon() common.Habit {
	return common.Habit{ID: h.ID, Name: h.Name, Color: h.Color, Archived: h.Archived, CountsForStreak: h.CountsForStreak}
}

func (d *offlineData) habit(id int) *apiHabit {
	for i := range d.Habits {
		if d.Habits[i].ID == id {
			return &d.Habits[i]
		}
	}
	return nil
}

// --- habits ---

func (s *offlineStore) listHabits() ([]common.Habit, error) {
	var out []common.Habit
	err := s.view(func(d *offlineData) error {
		s.remember(*d)
		for _, h := range d.Habits {
			if !h.Archived {
				out = append(out, h.toCommon())
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, err
}

func (s *offlineStore) addHabit(name, color string) (int, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 1 || n > 40 {
		return 0, fmt.Errorf("a subject name has 1 to 40 characters")
	}
	var id int
	err := s.update(func(d *offlineData) error {
		id = d.newID()
		d.Habits = append(d.Habits, apiHabit{ID: id, Name: name, Color: color, CountsForStreak: true})
		return nil
	})
	return id, err
}

func (s *offlineStore) setHabit(id int, fn func(h *apiHabit)) error {
	return s.update(func(d *offlineData) error {
		h := d.habit(id)
		if h == nil {
			return fmt.Errorf("habit not found")
		}
		fn(h)
		return nil
	})
}

func (s *offlineStore) getHabit(id int) (common.Habit, error) {
	var out common.Habit
	err := s.view(func(d *offlineData) error {
		h := d.habit(id)
		if h == nil {
			return fmt.Errorf("habit not found")
		}
		out = h.toCommon()
		return nil
	})
	return out, err
}

// --- sessions ---

// checkSession applies the same limits as the database, so a session kept
// offline can always be uploaded later.
func checkSession(d *offlineData, habitID int, start time.Time, actual, overtime, planned int) error {
	if d.habit(habitID) == nil {
		return fmt.Errorf("unknown subject")
	}
	if actual < 1 || actual > 57600 || overtime < 0 || overtime > actual || planned < 0 || planned > 1440 {
		return fmt.Errorf("a session lasts 1 second to 16 hours")
	}
	if start.Add(time.Duration(actual) * time.Second).After(time.Now().Add(5 * time.Minute)) {
		return fmt.Errorf("session ends in the future")
	}
	if start.Before(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return fmt.Errorf("session starts before 2020")
	}
	return nil
}

// createSession adds a session typed by hand. settle, if not nil, says where it
// starts, seeing the file as it is when it is written, or why it is not saved.
func (s *offlineStore) createSession(habitID, planned, actual, overtime int, completed bool, start time.Time,
	settle func(*offlineData) (time.Time, error)) error {
	return s.update(func(d *offlineData) error {
		habitID = s.restoreSubject(d, habitID)
		if settle != nil {
			var err error
			if start, err = settle(d); err != nil {
				return err
			}
		}
		if err := checkSession(d, habitID, start, actual, overtime, planned); err != nil {
			return err
		}
		d.Sessions = append(d.Sessions, apiSession{
			ID: d.newID(), HabitID: habitID, PlannedMinutes: planned, ActualSeconds: actual,
			OvertimeSeconds: overtime, Completed: completed, StartTime: start.UTC(), CreatedAt: time.Now().UTC(),
		})
		return nil
	})
}

// keepSessions adds timed sessions in one write, all or none, each cut as it
// would be when sent (see send): in pieces of at most 2 hours, and to the time
// that no session in the file has, with a message about the rest. With again
// (finishing a save that was cut off) one of the same subject, start second and
// length as one in the file is that session, and left out.
func (s *offlineStore) keepSessions(sessions []NewSession, again bool) error {
	return s.update(func(d *offlineData) error {
		var notes []common.Overlap
		for _, n := range sessions {
			n.HabitID = s.restoreSubject(d, n.HabitID)
			if again && hasSpan(spans(d.Sessions), n) {
				continue
			}
			if err := checkSession(d, n.HabitID, n.Start, n.ActualSeconds, n.OvertimeSeconds, n.PlannedMinutes); err != nil {
				return err
			}
			name := d.habit(n.HabitID).Name
			for _, long := range Pieces(n, CutLong(Span{Start: n.Start, Seconds: n.ActualSeconds})) {
				parts, note := freeParts(long, d.spans())
				if note != nil {
					note.Name = name
					notes = append(notes, *note)
				}
				for _, p := range parts {
					d.Sessions = append(d.Sessions, apiSession{
						ID: d.newID(), HabitID: p.HabitID, PlannedMinutes: p.PlannedMinutes, ActualSeconds: p.ActualSeconds,
						OvertimeSeconds: p.OvertimeSeconds, Completed: p.Completed, StartTime: p.Start.UTC(), CreatedAt: time.Now().UTC(),
					})
				}
			}
		}
		if notes == nil {
			return nil
		}
		return addNotes(s.notesPath(), notes...) // before the sessions
	})
}

// spans is the time the sessions in the file occupy, with their subjects' names.
func (d *offlineData) spans() []Span {
	out := spans(d.Sessions)
	for i := range out {
		if h := d.habit(out[i].HabitID); h != nil {
			out[i].Name = h.Name
		}
	}
	return out
}

// restoreSubject returns the id to save under for the subject this window
// knows as id. Another window may have moved the file to an account since: the
// subject is then put back, under its id or a new one if that is taken. Call it
// from update.
func (s *offlineStore) restoreSubject(d *offlineData, id int) int {
	was, ok := s.seen[id]
	if !ok {
		return id
	}
	if h := d.habit(id); h != nil && strings.EqualFold(h.Name, was.Name) {
		return id
	}
	for _, h := range d.Habits {
		if strings.EqualFold(h.Name, was.Name) {
			return h.ID
		}
	}
	if d.habit(was.ID) != nil {
		was.ID = d.newID()
	} else {
		d.NextID = max(d.NextID, was.ID+1)
	}
	d.Habits = append(d.Habits, was)
	return was.ID
}

// updateSession changes a session. settle is as in createSession.
func (s *offlineStore) updateSession(id, habitID int, start time.Time, actual, overtime int,
	settle func(*offlineData) (time.Time, error)) error {
	return s.update(func(d *offlineData) error {
		for i := range d.Sessions {
			if d.Sessions[i].ID != id {
				continue
			}
			se := &d.Sessions[i]
			if settle != nil {
				var err error
				if start, err = settle(d); err != nil {
					return err
				}
			}
			if err := checkSession(d, habitID, start, actual, overtime, se.PlannedMinutes); err != nil {
				return err
			}
			se.HabitID, se.StartTime, se.ActualSeconds, se.OvertimeSeconds = habitID, start.UTC(), actual, overtime
			return nil
		}
		return fmt.Errorf("session not found")
	})
}

func (s *offlineStore) deleteSession(id int) error {
	return s.update(func(d *offlineData) error {
		for i := range d.Sessions {
			if d.Sessions[i].ID == id {
				d.Sessions = append(d.Sessions[:i], d.Sessions[i+1:]...)
				return nil
			}
		}
		return nil
	})
}

// sessions returns every session, newest first, with its habit joined in,
// like fetchAllSessions.
func (s *offlineStore) sessions() ([]apiSession, error) {
	var out []apiSession
	err := s.view(func(d *offlineData) error {
		for _, se := range d.Sessions {
			if h := d.habit(se.HabitID); h != nil {
				hc := *h
				se.Habit = &hc
			}
			out = append(out, se)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.After(out[j].StartTime) })
	return out, err
}

// --- profile ---

func (s *offlineStore) profile() (Profile, error) {
	var p Profile
	err := s.view(func(d *offlineData) error {
		p = d.Profile
		if p.DailyGoalMinutes == 0 {
			p.DailyGoalMinutes = 240
		}
		return nil
	})
	return p, err
}

func (s *offlineStore) saveProfile(fields map[string]interface{}) error {
	return s.update(func(d *offlineData) error {
		p := &d.Profile
		for k, v := range fields {
			switch k {
			case "display_name":
				if str, ok := v.(string); ok {
					p.DisplayName = &str
				}
			case "timezone":
				if str, ok := v.(string); ok {
					p.Timezone = str
				}
			case "daily_goal_minutes":
				p.DailyGoalMinutes = toInt(v)
			case "streak_min_minutes":
				p.StreakMinMinutes = toInt(v)
			case "leeway_days_per_week":
				p.LeewayPerWeek = toInt(v)
			case "setup_done":
				if b, ok := v.(bool); ok {
					p.SetupDone = b
				}
			}
		}
		return nil
	})
}

func toInt(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

// --- todos ---

func (s *offlineStore) listTodos(date time.Time) ([]common.Todo, error) {
	key := date.Format("2006-01-02")
	var out []common.Todo
	err := s.view(func(d *offlineData) error {
		for _, t := range d.Todos {
			if t.EffectiveDate != key {
				continue
			}
			ct, err := t.toCommon()
			if err != nil {
				return err
			}
			out = append(out, ct)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, err
}

func (s *offlineStore) addTodo(text string) (common.Todo, error) {
	var t apiTodo
	err := s.update(func(d *offlineData) error {
		t = apiTodo{ID: d.newID(), Text: text, EffectiveDate: EffectiveDate(time.Now().Local()).Format("2006-01-02"), CreatedAt: time.Now().UTC()}
		d.Todos = append(d.Todos, t)
		return nil
	})
	if err != nil {
		return common.Todo{}, err
	}
	return t.toCommon()
}

func (s *offlineStore) setTodo(id int, fn func(t *apiTodo)) error {
	return s.update(func(d *offlineData) error {
		for i := range d.Todos {
			if d.Todos[i].ID == id {
				fn(&d.Todos[i])
				return nil
			}
		}
		return fmt.Errorf("todo not found")
	})
}

func (s *offlineStore) deleteTodo(id int) error {
	return s.update(func(d *offlineData) error {
		for i := range d.Todos {
			if d.Todos[i].ID == id {
				d.Todos = append(d.Todos[:i], d.Todos[i+1:]...)
				return nil
			}
		}
		return nil
	})
}

// --- moving offline data to an account ---

// OfflineSummary says what the offline file holds.
type OfflineSummary struct {
	Sessions int
	Hours    float64
	Habits   int
	Todos    int
	// KeptGoal is the account's own daily goal in minutes, when it differs
	// from the one set offline and was kept (the account was set up).
	KeptGoal int
}

// Empty reports whether there is nothing worth uploading.
func (s OfflineSummary) Empty() bool { return s.Sessions == 0 && s.Habits == 0 && s.Todos == 0 }

// OfflineContents summarises the offline file on this computer.
func OfflineContents() (OfflineSummary, error) {
	p, err := offlinePath()
	if err != nil {
		return OfflineSummary{}, err
	}
	var sum OfflineSummary
	err = (&offlineStore{path: p}).view(func(d *offlineData) error {
		sum.Habits, sum.Todos, sum.Sessions = len(d.Habits), len(d.Todos), len(d.Sessions)
		for _, se := range d.Sessions {
			sum.Hours += float64(se.ActualSeconds) / 3600
		}
		return nil
	})
	return sum, err
}

// UploadOffline adds the offline file's subjects, sessions and todos to the
// signed-in account, and its name, goal and time zone when the account has
// not been set up yet. Subjects with the same name are merged. On success
// the file is renamed (kept as a backup), so nothing is uploaded twice.
// Sessions go up in one request: all of them or none.
func (c *Client) UploadOffline() (OfflineSummary, error) {
	if c.Offline() {
		return OfflineSummary{}, fmt.Errorf("sign in first")
	}
	p, err := offlinePath()
	if err != nil {
		return OfflineSummary{}, err
	}
	store := &offlineStore{path: p}
	unlock, err := store.lock()
	if err != nil {
		return OfflineSummary{}, err
	}
	defer unlock()
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return OfflineSummary{}, nil // another window has just moved it
	}
	d, err := store.read()
	if err != nil {
		return OfflineSummary{}, err
	}
	var sum OfflineSummary

	// Subjects: reuse the account's subject of the same name (archived ones
	// included), else add it.
	data, err := c.doRequest("GET", "/rest/v1/habits?select=id,name,color,archived,counts_for_streak", nil, nil)
	if err != nil {
		return sum, err
	}
	var remote []apiHabit
	if err := json.Unmarshal(data, &remote); err != nil {
		return sum, fmt.Errorf("decoding habits: %w", err)
	}
	byName := map[string]int{}
	for _, h := range remote {
		byName[strings.ToLower(h.Name)] = h.ID
	}
	idMap := map[int]int{}
	for _, h := range d.Habits {
		if id, ok := byName[strings.ToLower(h.Name)]; ok {
			idMap[h.ID] = id
			continue
		}
		id, err := c.AddHabit(h.Name, h.Color)
		if err != nil {
			return sum, fmt.Errorf("adding subject %q: %w", h.Name, err)
		}
		idMap[h.ID] = id
		byName[strings.ToLower(h.Name)] = id
		sum.Habits++
		if h.Archived {
			_ = c.ArchiveHabit(id)
		}
		if !h.CountsForStreak {
			_ = c.SetHabitCountsForStreak(id, false)
		}
	}

	var rows []map[string]interface{}
	for _, se := range d.Sessions {
		id, ok := idMap[se.HabitID]
		if !ok {
			continue
		}
		rows = append(rows, map[string]interface{}{
			"habit_id": id, "planned_minutes": se.PlannedMinutes, "actual_seconds": se.ActualSeconds,
			"overtime_seconds": se.OvertimeSeconds, "completed": se.Completed,
			"start_time": se.StartTime.UTC().Format(time.RFC3339),
		})
		sum.Sessions++
		sum.Hours += float64(se.ActualSeconds) / 3600
	}
	if len(rows) > 0 {
		if _, err := c.doRequest("POST", "/rest/v1/sessions", rows, nil); err != nil {
			return OfflineSummary{}, fmt.Errorf("adding sessions: %w", rpcError(err))
		}
	}

	var todos []map[string]interface{}
	for _, t := range d.Todos {
		row := map[string]interface{}{"text": t.Text, "completed": t.Completed, "effective_date": t.EffectiveDate}
		if t.CompletedAt != nil {
			row["completed_at"] = t.CompletedAt.UTC().Format(time.RFC3339)
		}
		todos = append(todos, row)
	}
	if len(todos) > 0 {
		// Sessions are in; losing todos is not worth failing for.
		if _, err := c.doRequest("POST", "/rest/v1/todos", todos, nil); err == nil {
			sum.Todos = len(todos)
		}
	}

	if prof, err := c.GetProfile(); err == nil && !prof.SetupDone && d.Profile.SetupDone {
		fields := map[string]interface{}{"daily_goal_minutes": d.Profile.DailyGoalMinutes}
		if d.Profile.DisplayName != nil && *d.Profile.DisplayName != "" {
			fields["display_name"] = *d.Profile.DisplayName
		}
		if d.Profile.Timezone != "" {
			fields["timezone"] = d.Profile.Timezone
		}
		_ = c.SaveProfile(fields)
	} else if err == nil && prof.SetupDone && d.Profile.SetupDone && prof.DailyGoalMinutes != d.Profile.DailyGoalMinutes {
		sum.KeptGoal = prof.DailyGoalMinutes
	}

	backup := strings.TrimSuffix(p, ".json") + "-uploaded-" + time.Now().Format("20060102-150405") + ".json"
	if err := renameFile(p, backup); err != nil {
		return sum, fmt.Errorf("uploaded, but could not set the offline file aside: %w", err)
	}
	return sum, nil
}
