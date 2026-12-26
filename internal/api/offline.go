package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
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
	Sent     []sentCut    `json:"sent,omitempty"`
	// Handed holds, per account, the sessions of this file that a move gave
	// the send queue, by their ids here and as queued. It is written before
	// the queue: a move tried again queues them as they were and never posts
	// them, and the queue sends none of them while this file is there.
	Handed map[string]map[int]NewSession `json:"handed,omitempty"`
}

// sentCut is a session of the file that was sent to an account not as it is.
// Both are in the account's terms: its subject, and the times sent.
type sentCut struct {
	Session NewSession   `json:"session"`
	Pieces  []NewSession `json:"pieces"`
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

// NewMovingClient is offline use for what moves to an account. It also knows the
// subjects of the file that was moved last, so that a run noted by a window that
// was killed after that move is still saved on its subject. Unlike
// NewOfflineClient it makes no offline file until something is saved.
func NewMovingClient() (*Client, error) {
	p, err := offlinePath()
	if err != nil {
		return nil, err
	}
	s := &offlineStore{path: p}
	moved, _ := filepath.Glob(strings.TrimSuffix(p, ".json") + "-uploaded-*.json") // by name, so by time
	if len(moved) > 0 {
		if d, err := (&offlineStore{path: moved[len(moved)-1]}).read(); err == nil {
			s.remember(d)
		}
	}
	err = s.view(func(d *offlineData) error {
		s.remember(*d)
		return nil
	})
	if err != nil {
		return nil, err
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
		for _, h := range append(d.Habits, s.moved(d)...) {
			if !h.Archived {
				out = append(out, h.toCommon())
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, err
}

// TakenError says that there is a subject of this name already.
type TakenError string

func (e TakenError) Error() string { return "You already have " + string(e) + "." }

func (s *offlineStore) addHabit(name, color string) (int, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 1 || n > 40 {
		return 0, fmt.Errorf("a subject name has 1 to 40 characters")
	}
	var id int
	err := s.update(func(d *offlineData) error {
		// Looked at under the file lock: two windows cannot both add it.
		for _, h := range d.Habits {
			if !h.Archived && strings.EqualFold(h.Name, name) {
				return TakenError(h.Name)
			}
		}
		for was := range s.seen { // never the number of a remembered subject
			d.NextID = max(d.NextID, was+1)
		}
		id = d.newID()
		d.Habits = append(d.Habits, apiHabit{ID: id, Name: name, Color: color, CountsForStreak: true})
		return nil
	})
	return id, err
}

func (s *offlineStore) setHabit(id int, fn func(h *apiHabit)) error {
	return s.update(func(d *offlineData) error {
		h := d.habit(s.restoreSubject(d, id))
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
		h := d.habit(s.restoreSubject(d, id)) // d is a copy: nothing is written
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
	return checkLimits(start, actual, overtime, planned, time.Now().Add(5*time.Minute))
}

// checkLimits says why the database would refuse a session of these numbers,
// where latest is the latest it may end.
func checkLimits(start time.Time, actual, overtime, planned int, latest time.Time) error {
	if actual < 1 || actual > 57600 || overtime < 0 || overtime > actual || planned < 0 || planned > 1440 {
		return fmt.Errorf("a session lasts 1 second to 16 hours")
	}
	if start.Add(time.Duration(actual) * time.Second).After(latest) {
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
			parts, more := freeLong(n, d.habit(n.HabitID).Name, d.spans())
			notes = append(notes, more...)
			for _, p := range parts {
				d.Sessions = append(d.Sessions, apiSession{
					ID: d.newID(), HabitID: p.HabitID, PlannedMinutes: p.PlannedMinutes, ActualSeconds: p.ActualSeconds,
					OvertimeSeconds: p.OvertimeSeconds, Completed: p.Completed, StartTime: p.Start.UTC(), CreatedAt: time.Now().UTC(),
				})
			}
		}
		if notes == nil {
			return nil
		}
		return addNotes(s.notesPath(), notes...) // before the sessions
	})
}

// freeLong is n, a session of the subject name, in pieces of at most 2 hours,
// each cut to the time that taken leaves free, and the messages about the rest.
func freeLong(n NewSession, name string, taken []Span) (parts []NewSession, notes []common.Overlap) {
	for _, long := range Pieces(n, CutLong(Span{Start: n.Start, Seconds: n.ActualSeconds})) {
		free, note := freeParts(long, taken)
		if note != nil {
			note.Name = name
			notes = append(notes, *note)
		}
		parts = append(parts, free...)
	}
	return parts, notes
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

// moved is the subjects this window has listed whose name is not in d: another
// window has moved the file to an account. They stay listed, as they can still
// be saved on (see restoreSubject).
func (s *offlineStore) moved(d *offlineData) []apiHabit {
	var out []apiHabit
	for _, was := range s.seen {
		if !slices.ContainsFunc(d.Habits, func(h apiHabit) bool { return strings.EqualFold(h.Name, was.Name) }) {
			out = append(out, was)
		}
	}
	return out
}

// restoreSubject returns the id to save under for the subject this window
// knows as id. Another window may have moved the file to an account since: the
// subject is then put back, under its id or a new one if that is taken. Call it
// from update, or from view to only look.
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
// the file is renamed (kept as a backup). Until then it stays and can be moved
// again: what a try that was cut off has added is not added twice.
// Sessions go up in one request: all of them or none. Those the database would
// refuse are left out of it and go to the send queue, which keeps them on this
// computer, says why and tries again.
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

	// Subjects: reuse the account's subject of the same name, an active one
	// before an archived one, else add it. An archived one comes back when the
	// subject was active offline: it was used just now.
	data, err := c.doRequest("GET", "/rest/v1/habits?select=id,name,color,archived,counts_for_streak", nil, nil)
	if err != nil {
		return sum, err
	}
	var remote []apiHabit
	if err := json.Unmarshal(data, &remote); err != nil {
		return sum, fmt.Errorf("decoding habits: %w", err)
	}
	byName, names := map[string]apiHabit{}, map[int]string{} // names by the account's ids
	for _, h := range remote {
		if was, ok := byName[strings.ToLower(h.Name)]; !ok || was.Archived {
			byName[strings.ToLower(h.Name)] = h
		}
		names[h.ID] = h.Name
	}
	idMap := map[int]int{}
	for _, h := range d.Habits {
		if was, ok := byName[strings.ToLower(h.Name)]; ok {
			if was.Archived && !h.Archived {
				if err := c.unarchiveHabit(was.ID); err != nil {
					return sum, fmt.Errorf("bringing back subject %q: %w", h.Name, rpcError(err))
				}
				was.Archived = false
				byName[strings.ToLower(h.Name)] = was
			}
			idMap[h.ID] = was.ID
			continue
		}
		id, err := c.AddHabit(h.Name, h.Color)
		if err != nil {
			return sum, fmt.Errorf("adding subject %q: %w", h.Name, err)
		}
		idMap[h.ID] = id
		byName[strings.ToLower(h.Name)], names[id] = apiHabit{ID: id, Archived: h.Archived}, h.Name
		sum.Habits++
		if h.Archived {
			_ = c.ArchiveHabit(id)
		}
		if !h.CountsForStreak {
			_ = c.SetHabitCountsForStreak(id, false)
		}
	}

	var sessions, refused []NewSession
	handed := map[int]NewSession{} // the refused, by their ids in the file
	// By the server's clock, as a wrong one here is how a session comes to end
	// in the future. One set aside too early is sent a moment later.
	latest := time.Now().Add(-c.clockAhead() + time.Minute)
	for _, se := range d.Sessions {
		if n, ok := d.Handed[c.userID][se.ID]; ok { // by a try that was stopped
			refused, handed[se.ID] = append(refused, n), n
		} else if id, ok := idMap[se.HabitID]; ok {
			n := NewSession{
				HabitID: id, PlannedMinutes: se.PlannedMinutes, ActualSeconds: se.ActualSeconds,
				OvertimeSeconds: se.OvertimeSeconds, Completed: se.Completed,
				Start: se.StartTime.Truncate(time.Second), // as it is sent
			}
			if checkLimits(n.Start, n.ActualSeconds, n.OvertimeSeconds, n.PlannedMinutes, latest) != nil {
				refused, handed[se.ID] = append(refused, n), n
			} else {
				sessions = append(sessions, n)
			}
		}
	}
	if err := c.moveSessions(sessions, names, &sum, store, &d); err != nil {
		return OfflineSummary{}, fmt.Errorf("adding sessions: %w", rpcError(err))
	}
	if err := c.moveTodos(d.Todos); err != nil {
		return OfflineSummary{}, fmt.Errorf("adding to-dos: %w", rpcError(err))
	}
	sum.Todos = len(d.Todos)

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

	// Messages of offline use that were not seen yet move along.
	if notes := readNotes(store.notesPath()); notes != nil {
		if err := c.keepNotes(notes); err != nil {
			return sum, err
		}
		if err := writeNotes(store.notesPath(), nil); err != nil {
			return sum, err
		}
	}

	// Last, so that a move that fails sets nothing aside; before the file goes.
	// Noted in the file first (see offlineData.Handed).
	if len(refused) > 0 {
		if d.Handed == nil {
			d.Handed = map[string]map[int]NewSession{}
		}
		d.Handed[c.userID] = handed
		err := store.write(d)
		if err == nil {
			err = c.keepAgain(refused)
		}
		if err != nil {
			return sum, fmt.Errorf("keeping the sessions that cannot be moved: %w", err)
		}
	}

	backup := strings.TrimSuffix(p, ".json") + "-uploaded-" + time.Now().Format("20060102-150405") + ".json"
	if err := renameFile(p, backup); err != nil {
		return sum, fmt.Errorf("uploaded, but could not set the offline file aside: %w", err)
	}
	return sum, nil
}

// moveSessions adds sessions of the offline file to the account, all in one
// request or none, and counts in sum those that are there then. One that is
// there already is left out. The others are cut against the account's sessions,
// not against each other, with the messages about that written first. d is the
// file, which store keeps locked.
func (c *Client) moveSessions(sessions []NewSession, names map[int]string, sum *OfflineSummary,
	store *offlineStore, d *offlineData) error {
	if len(sessions) == 0 {
		return nil
	}
	slices.SortStableFunc(sessions, func(a, b NewSession) int { return a.Start.Compare(b.Start) })
	var last time.Time
	for _, n := range sessions {
		if end := n.Start.Add(time.Duration(n.ActualSeconds) * time.Second); end.After(last) {
			last = end
		}
	}
	// From 16 hours before the first one starts, as in stored.
	found, err := readPeriod(c, "sessions", "id,habit_id,start_time,actual_seconds,habits(name)", "start_time",
		sessions[0].Start.Add(-16*time.Hour), last, func(s apiSession) (int, time.Time) { return s.ID, s.StartTime })
	if err != nil {
		return err
	}
	account := spans(found)

	count := func(seconds int) {
		if seconds > 0 {
			sum.Sessions++
			sum.Hours += float64(seconds) / 3600
		}
	}
	var cut []NewSession    // the sessions that are not there
	var send [][]NewSession // what to send of each of them
	var notes []common.Overlap
	for _, n := range sessions {
		if hasSpan(account, n) {
			count(n.ActualSeconds)
		} else if seconds := sentBefore(n, account, d.Sent); seconds > 0 {
			count(seconds)
		} else {
			parts, note := freeParts(n, account)
			if note != nil {
				note.Name = names[n.HabitID]
				notes = append(notes, *note)
			}
			cut, send = append(cut, n), append(send, parts)
		}
	}
	post := func(header map[string]string) error {
		if err := c.keepNotes(notes); err != nil {
			return err
		}
		if err := store.noteSent(d, cut, send); err != nil {
			return err
		}
		return c.postSessions(send, header)
	}
	// Without the header: sessions from before the rules stay as they are.
	err = post(nil)
	if rulesRefused(err) {
		// The database now checks everyone: in pieces of at most 2 hours, and
		// cut against each other too, from old to new.
		taken := account
		notes = nil
		for i, parts := range send {
			send[i] = nil
			for _, n := range parts {
				free, more := freeLong(n, names[n.HabitID], taken)
				send[i], notes = append(send[i], free...), append(notes, more...)
				for _, p := range free {
					taken = append(taken, Span{HabitID: p.HabitID, Name: names[p.HabitID], Start: p.Start, Seconds: p.ActualSeconds})
				}
			}
		}
		err = post(rulesHeader)
	}
	if err != nil {
		return err
	}
	for _, parts := range send {
		seconds := 0
		for _, p := range parts {
			seconds += p.ActualSeconds
		}
		count(seconds)
	}
	return nil
}

// unmoved are the sessions that a move of the offline file, not yet over, has
// given the queue. Sent now, one could be stored at an earlier start, as with a
// fast clock, and a later try of the move would not know it there.
func (c *Client) unmoved() map[int]NewSession {
	p, err := offlinePath()
	if err != nil {
		return nil
	}
	d, _ := (&offlineStore{path: p}).read() // a damaged file holds nothing back
	return d.Handed[c.userID]
}

// sameSession reports whether two have the subject, start second and length in
// common.
func sameSession(a, b NewSession) bool {
	return a.HabitID == b.HabitID && a.Start.Unix() == b.Start.Unix() && a.ActualSeconds == b.ActualSeconds
}

// sentBefore is the length of the pieces n was sent as by a try that was cut
// off, or 0. A request is stored whole or not at all, so one of them in the
// account shows it: the person may have changed the others since.
func sentBefore(n NewSession, account []Span, sent []sentCut) (seconds int) {
	for _, s := range sent {
		there := func(p NewSession) bool { return hasSpan(account, p) }
		if sameSession(s.Session, n) && slices.ContainsFunc(s.Pieces, there) {
			for _, p := range s.Pieces {
				seconds += p.ActualSeconds
			}
		}
	}
	return seconds
}

// noteSent writes in the file how the sessions cut are about to be sent, where
// that is not as they are: what the account then holds does not show what they
// were. Notes of other sessions stay. Call it while holding the lock.
func (s *offlineStore) noteSent(d *offlineData, cut []NewSession, send [][]NewSession) error {
	changed := false
	for i, n := range cut {
		if len(send[i]) == 0 || len(send[i]) == 1 && sameSession(send[i][0], n) {
			continue
		}
		d.Sent = slices.DeleteFunc(d.Sent, func(o sentCut) bool { return sameSession(o.Session, n) })
		d.Sent, changed = append(d.Sent, sentCut{n, send[i]}), true
	}
	if !changed {
		return nil
	}
	return s.write(*d)
}

// postSessions adds the sessions in one request.
func (c *Client) postSessions(send [][]NewSession, header map[string]string) error {
	var rows []map[string]interface{}
	for _, parts := range send {
		for _, p := range parts {
			rows = append(rows, p.row())
		}
	}
	if rows == nil {
		return nil
	}
	_, err := c.doRequest("POST", "/rest/v1/sessions", rows, header)
	return err
}

// rulesRefused reports whether the database refused a post for the rules for
// sessions.
func rulesRefused(err error) bool {
	var apiErr *APIError
	var body struct{ Hint string }
	return errors.As(err, &apiErr) && apiErr.Status == 429 &&
		json.Unmarshal([]byte(apiErr.Body), &body) == nil && strings.HasPrefix(body.Hint, "tpom_")
}

// keepNotes adds messages to those of the account.
func (c *Client) keepNotes(notes []common.Overlap) error {
	if len(notes) == 0 {
		return nil
	}
	path, err := c.notesPath()
	if err != nil {
		return err
	}
	return withOutbox(c.userID, func([]map[string]interface{}) error { return addNotes(path, notes...) })
}

// moveTodos adds the offline file's to-dos to the account, leaving out what a
// try that was cut off has added: the same text, day and moment of creation.
func (c *Client) moveTodos(todos []apiTodo) error {
	if len(todos) == 0 {
		return nil
	}
	// This computer notes nanoseconds, the database keeps microseconds.
	for i := range todos {
		todos[i].CreatedAt = todos[i].CreatedAt.Truncate(time.Microsecond).UTC()
	}
	byCreation := func(a, b apiTodo) int { return a.CreatedAt.Compare(b.CreatedAt) }
	found, err := readPeriod(c, "todos", "id,text,effective_date,created_at", "created_at",
		slices.MinFunc(todos, byCreation).CreatedAt, slices.MaxFunc(todos, byCreation).CreatedAt,
		func(t apiTodo) (int, time.Time) { return t.ID, t.CreatedAt })
	if err != nil {
		return err
	}
	type same struct {
		text, day string
		created   int64
	}
	there := map[same]bool{}
	for _, t := range found {
		there[same{t.Text, t.EffectiveDate, t.CreatedAt.UnixMicro()}] = true
	}
	var rows []map[string]interface{}
	for _, t := range todos {
		if there[same{t.Text, t.EffectiveDate, t.CreatedAt.UnixMicro()}] {
			continue
		}
		var done interface{} // the rows of one request all need the same keys
		if t.CompletedAt != nil {
			done = t.CompletedAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, map[string]interface{}{"text": t.Text, "completed": t.Completed, "effective_date": t.EffectiveDate,
			"created_at": t.CreatedAt.Format(time.RFC3339Nano), "completed_at": done})
	}
	if rows == nil {
		return nil
	}
	_, err = c.doRequest("POST", "/rest/v1/todos", rows, nil)
	return err
}

// readPeriod reads the account's rows of table with col from first to last, in
// pages in that order; place gives a row's id and col. The server caps a reply,
// so it goes on until a page brings nothing new.
func readPeriod[T any](c *Client, table, cols, col string, first, last time.Time, place func(T) (int, time.Time)) ([]T, error) {
	var rows []T
	seen := map[int]bool{}
	for more := true; more; {
		q := url.Values{"select": {cols}, "order": {col + ",id"}}
		q.Add(col, "gte."+first.UTC().Format(time.RFC3339Nano))
		q.Add(col, "lte."+last.UTC().Format(time.RFC3339Nano))
		data, err := c.doRequest("GET", "/rest/v1/"+table+"?"+q.Encode(), nil, nil)
		if err != nil {
			return nil, err
		}
		var page []T
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("decoding %s: %w", table, err)
		}
		more = false
		for _, row := range page {
			if id, at := place(row); !seen[id] {
				seen[id], more, first = true, true, at
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}
