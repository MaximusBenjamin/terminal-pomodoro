package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

const (
	supabaseURL     = "https://dqnvsgtksqhbrmqchlds.supabase.co"
	supabaseAnonKey = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJzdXBhYmFzZSIsInJlZiI6ImRxbnZzZ3Rrc3FoYnJtcWNobGRzIiwicm9sZSI6ImFub24iLCJpYXQiOjE3NzUxNjQxNDMsImV4cCI6MjA5MDc0MDE0M30.ew7OMJlZQDdpi1d7Mfe6s7kcA6wuNtAIZxFGNdVBxjw"
)

// Client is a Supabase REST API client that provides the same interface as store.Store.
type Client struct {
	baseURL string
	anonKey string
	// userID is the Supabase user id (JWT "sub"); see liveStateFilter. A
	// renewal never changes the account, so it never changes either.
	userID     string
	email      string
	httpClient *http.Client
	// mu guards the tokens and renewing, as requests run at the same time.
	mu           sync.Mutex
	authToken    string
	refreshToken string
	renewing     func() error // the renewal under way, if any
	// notSaved is the access token auth.json still holds when the sign-in
	// here is newer but could not be written (see renewAuth).
	notSaved string
	// local is set when tpom is used without an account: everything is kept
	// in the offline file instead (see offline.go).
	local *offlineStore
	// queue is what this client remembers about the sessions it queued (see
	// outbox.go).
	queue queueState
	// ahead is how far this computer's clock was ahead of the server's at the
	// last reply, in nanoseconds (see clockAhead).
	ahead atomic.Int64
}

// NewClient creates a new Supabase API client with the stored auth token. It
// asks the server nothing: an old sign-in is renewed by the first request that
// is refused for it.
func NewClient() (*Client, error) {
	base, key, err := backend()
	if err != nil {
		return nil, err
	}
	auth, err := LoadAuth()
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}

	c := &Client{
		baseURL:      base,
		anonKey:      key,
		authToken:    auth.AccessToken,
		refreshToken: auth.RefreshToken,
		userID:       userIDFromJWT(auth.AccessToken),
		email:        auth.Email,
		httpClient:   &http.Client{Timeout: 15 * time.Second},
	}
	return c, nil
}

// Email is the signed-in account's email ("" offline).
func (c *Client) Email() string { return c.email }

// NewClientWithToken creates a client with a specific auth token (used during login/register).
func NewClientWithToken(token string) *Client {
	base, key, _ := backend() // a bad override leaves base empty: requests fail
	return &Client{
		baseURL:    base,
		anonKey:    key,
		authToken:  token,
		userID:     userIDFromJWT(token),
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

// userIDFromJWT extracts the Supabase user id (the "sub" claim) from a Supabase
// access token without verifying it (the server still enforces auth/RLS). The
// live_state writers need it to scope their UPDATEs — see liveStateFilter.
func userIDFromJWT(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return claims.Sub
}

// Close is a no-op for the API client (satisfies the same pattern as store.Store).
func (c *Client) Close() error {
	return nil
}

// noteClock remembers the difference between the server's clock, from the
// Date header of a reply, and this computer's.
func (c *Client) noteClock(resp *http.Response) {
	if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		c.ahead.Store(int64(time.Since(t)))
	}
}

// clockAhead is how far this computer's clock is ahead of the server's.
func (c *Client) clockAhead() time.Duration { return time.Duration(c.ahead.Load()) }

func (c *Client) tokens() (access, refresh string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.authToken, c.refreshToken
}

// renew replaces the access token stale, which the server no longer takes.
// Every request that asks while a renewal is under way shares its result.
func (c *Client) renew(stale string) error {
	c.mu.Lock()
	if c.authToken != stale {
		c.mu.Unlock()
		return nil // renewed since the request was made
	}
	if c.renewing == nil {
		mine, notSaved := AuthToken{AccessToken: c.authToken, RefreshToken: c.refreshToken}, c.notSaved
		c.renewing = sync.OnceValue(func() error {
			auth, saved, err := renewAuth(stale, c.userID, mine, notSaved)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.renewing = nil
			if err == nil {
				c.authToken, c.refreshToken = auth.AccessToken, auth.RefreshToken
				switch {
				case saved:
					c.notSaved = ""
				case c.notSaved == "":
					c.notSaved = stale
				}
			}
			return err
		})
	}
	renewal := c.renewing
	c.mu.Unlock()
	return renewal()
}

// doRequest performs an HTTP request to the Supabase REST API.
func (c *Client) doRequest(method, path string, body interface{}, headers map[string]string) ([]byte, error) {
	data, _, err := c.doRequestHeader(method, path, body, headers)
	return data, err
}

// doRequestHeader is doRequest, returning the headers of the reply too.
func (c *Client) doRequestHeader(method, path string, body interface{}, headers map[string]string) ([]byte, http.Header, error) {
	if c.local != nil {
		return nil, nil, ErrOffline // every offline call is answered from the file before this
	}
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("marshaling request body: %w", err)
		}
		payload = b
	}

	access, refresh := c.tokens()
	status, data, header, err := c.roundTrip(method, path, payload, headers, access)
	// An old access token is renewed and the request tried again. The token
	// another window saved can be old too: hence a second round.
	for try := 0; try < 2 && err == nil && oldSignIn(status, data) && refresh != ""; try++ {
		if err := c.renew(access); err != nil {
			return nil, nil, err
		}
		access, refresh = c.tokens()
		status, data, header, err = c.roundTrip(method, path, payload, headers, access)
	}
	if err != nil {
		return nil, nil, err
	}
	if status < 200 || status >= 300 {
		return nil, nil, &APIError{Status: status, Body: string(data)}
	}
	return data, header, nil
}

// oldSignIn reports whether a reply refuses the access token. The database
// says 401 to that, the sign-in server 403.
func oldSignIn(status int, reply []byte) bool {
	code, _ := authRefusal(&APIError{status, string(reply)})
	return status == 401 || status == 403 && (code == "bad_jwt" || code == "session_not_found")
}

// roundTrip sends one request and reads the reply.
func (c *Client) roundTrip(method, path string, payload []byte, headers map[string]string, access string) (int, []byte, http.Header, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, c.baseURL+path, body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("apikey", c.anonKey)
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()
	c.noteClock(resp)

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("reading response: %w", err)
	}
	return resp.StatusCode, data, resp.Header, nil
}

// --- Habit types and methods ---

type apiHabit struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Color           string `json:"color"`
	Archived        bool   `json:"archived"`
	CountsForStreak bool   `json:"counts_for_streak"`
}

func (c *Client) ListHabits() ([]common.Habit, error) {
	if c.local != nil {
		return c.local.listHabits()
	}
	data, err := c.doRequest("GET", "/rest/v1/habits?archived=eq.false&order=name", nil, nil)
	if err != nil {
		return nil, err
	}

	var apiHabits []apiHabit
	if err := json.Unmarshal(data, &apiHabits); err != nil {
		return nil, fmt.Errorf("decoding habits: %w", err)
	}

	habits := make([]common.Habit, len(apiHabits))
	for i, h := range apiHabits {
		habits[i] = common.Habit{
			ID:              h.ID,
			Name:            h.Name,
			Color:           h.Color,
			Archived:        h.Archived,
			CountsForStreak: h.CountsForStreak,
		}
	}
	c.remember(func(r *remembered) { r.Habits = apiHabits })
	return habits, nil
}

func (c *Client) AddHabit(name, color string) (int, error) {
	if c.local != nil {
		return c.local.addHabit(name, color)
	}
	body := map[string]interface{}{
		"name":  name,
		"color": color,
	}
	headers := map[string]string{
		"Prefer": "return=representation",
	}
	data, err := c.doRequest("POST", "/rest/v1/habits", body, headers)
	if err != nil {
		return 0, err
	}

	var result []apiHabit
	if err := json.Unmarshal(data, &result); err != nil {
		return 0, fmt.Errorf("decoding created habit: %w", err)
	}
	if len(result) == 0 {
		return 0, fmt.Errorf("no habit returned after insert")
	}
	return result[0].ID, nil
}

// ArchiveHabit hides a habit from the lists and the timer. Its sessions and
// hours stay; the database refuses to delete a habit that still has sessions.
func (c *Client) ArchiveHabit(id int) error {
	if c.local != nil {
		return c.local.setHabit(id, func(h *apiHabit) { h.Archived = true })
	}
	path := fmt.Sprintf("/rest/v1/habits?id=eq.%d", id)
	_, err := c.doRequest("PATCH", path, map[string]interface{}{"archived": true}, nil)
	return err
}

// unarchiveHabit brings an account's habit back into the lists and the timer.
func (c *Client) unarchiveHabit(id int) error {
	path := fmt.Sprintf("/rest/v1/habits?id=eq.%d", id)
	_, err := c.doRequest("PATCH", path, map[string]interface{}{"archived": false}, nil)
	return err
}

func (c *Client) GetHabit(id int) (common.Habit, error) {
	if c.local != nil {
		return c.local.getHabit(id)
	}
	path := fmt.Sprintf("/rest/v1/habits?id=eq.%d", id)
	data, err := c.doRequest("GET", path, nil, nil)
	if err != nil {
		return common.Habit{}, err
	}

	var apiHabits []apiHabit
	if err := json.Unmarshal(data, &apiHabits); err != nil {
		return common.Habit{}, fmt.Errorf("decoding habit: %w", err)
	}
	if len(apiHabits) == 0 {
		return common.Habit{}, fmt.Errorf("habit not found")
	}

	h := apiHabits[0]
	return common.Habit{
		ID:              h.ID,
		Name:            h.Name,
		Color:           h.Color,
		Archived:        h.Archived,
		CountsForStreak: h.CountsForStreak,
	}, nil
}

// SetHabitCountsForStreak toggles whether a habit is required for the daily
// completion check that drives the streak counter.
func (c *Client) SetHabitCountsForStreak(id int, counts bool) error {
	if c.local != nil {
		return c.local.setHabit(id, func(h *apiHabit) { h.CountsForStreak = counts })
	}
	body := map[string]interface{}{"counts_for_streak": counts}
	path := fmt.Sprintf("/rest/v1/habits?id=eq.%d", id)
	_, err := c.doRequest("PATCH", path, body, nil)
	return err
}

// --- Session types and methods ---

type apiSession struct {
	ID              int       `json:"id"`
	HabitID         int       `json:"habit_id"`
	PlannedMinutes  int       `json:"planned_minutes"`
	ActualSeconds   int       `json:"actual_seconds"`
	OvertimeSeconds int       `json:"overtime_seconds"`
	Completed       bool      `json:"completed"`
	StartTime       time.Time `json:"start_time"`
	CreatedAt       time.Time `json:"created_at"`
	Habit           *apiHabit `json:"habits,omitempty"` // joined via PostgREST select
}

// SessionWithHabit mirrors store.SessionWithHabit for display in the log view.
type SessionWithHabit struct {
	ID         int
	HabitID    int
	HabitName  string
	HabitColor string
	StartTime  time.Time
	EndTime    time.Time
	ActualSecs int
	Overtime   int // overtime_seconds
	Completed  bool
}

func (c *Client) CreateManualSession(habitID int, startTime, endTime time.Time, actualSeconds int) error {
	plannedMinutes := actualSeconds / 60
	if c.local != nil {
		return c.local.createSession(habitID, plannedMinutes, actualSeconds, 0, true, startTime, nil)
	}
	body := map[string]interface{}{
		"habit_id":         habitID,
		"planned_minutes":  plannedMinutes,
		"actual_seconds":   actualSeconds,
		"overtime_seconds": 0,
		"completed":        true,
		"start_time":       startTime.Format(time.RFC3339),
	}
	_, err := c.doRequest("POST", "/rest/v1/sessions", body, nil)
	return err
}

// ErrGone means the session or todo to be changed is not there any more.
var ErrGone = errors.New("it was deleted elsewhere")

// change sends a PATCH and asks for the rows it changed: none means ErrGone.
func (c *Client) change(path string, body interface{}, headers map[string]string) error {
	asked := map[string]string{"Prefer": "return=representation"}
	maps.Copy(asked, headers) // headers may be shared: it is not written to
	data, err := c.doRequest("PATCH", path, body, asked)
	if err != nil {
		return err
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		return fmt.Errorf("decoding the changed rows: %w", err)
	}
	if len(rows) == 0 {
		return ErrGone
	}
	return nil
}

// UpdateSession changes a session's habit, start and length. Planned minutes
// and completed are left as recorded; overtime moves with the length change
// (see EditedOvertime) so an edit does not wipe it. The database checks the
// rules for sessions (see EditSession, which checks them first).
func (c *Client) UpdateSession(id, habitID int, startTime time.Time, actualSeconds, overtimeSeconds int) error {
	if c.local != nil {
		return c.local.updateSession(id, habitID, startTime, actualSeconds, overtimeSeconds, nil)
	}
	body := map[string]interface{}{
		"habit_id":         habitID,
		"actual_seconds":   actualSeconds,
		"overtime_seconds": overtimeSeconds,
		"start_time":       startTime.Format(time.RFC3339),
	}
	path := fmt.Sprintf("/rest/v1/sessions?id=eq.%d", id)
	return c.refusedChange(c.change(path, body, rulesHeader))
}

func (c *Client) DeleteSession(id int) error {
	if c.local != nil {
		return c.local.deleteSession(id)
	}
	path := fmt.Sprintf("/rest/v1/sessions?id=eq.%d", id)
	_, err := c.doRequest("DELETE", path, nil, nil)
	return err
}

func (c *Client) ListSessionsWithHabits(limit int) ([]SessionWithHabit, error) {
	var apiSessions []apiSession
	if c.local != nil {
		all, err := c.local.sessions()
		if err != nil {
			return nil, err
		}
		apiSessions = all[:min(limit, len(all))]
	} else {
		path := "/rest/v1/sessions?select=*,habits(name,color)&order=start_time.desc&limit=" + url.QueryEscape(strconv.Itoa(limit))
		data, err := c.doRequest("GET", path, nil, nil)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &apiSessions); err != nil {
			return nil, fmt.Errorf("decoding sessions: %w", err)
		}
	}
	return withHabits(apiSessions), nil
}

// AllSessionsWithHabits returns every session, newest first, with its
// habit's name and colour: what the Stats tab is drawn from.
func (c *Client) AllSessionsWithHabits() ([]SessionWithHabit, error) {
	all, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}
	return withHabits(all), nil
}

func withHabits(apiSessions []apiSession) []SessionWithHabit {
	result := make([]SessionWithHabit, len(apiSessions))
	for i, s := range apiSessions {
		habitName := ""
		habitColor := ""
		if s.Habit != nil {
			habitName = s.Habit.Name
			habitColor = s.Habit.Color
		}
		endTime := s.StartTime.Add(time.Duration(s.ActualSeconds) * time.Second)
		result[i] = SessionWithHabit{
			ID:         s.ID,
			HabitID:    s.HabitID,
			HabitName:  habitName,
			HabitColor: habitColor,
			StartTime:  s.StartTime.Local(),
			EndTime:    endTime.Local(),
			ActualSecs: s.ActualSeconds,
			Overtime:   s.OvertimeSeconds,
			Completed:  s.Completed,
		}
	}
	return result
}

// --- Aggregate query types (mirror store types) ---

// DailyHours represents hours for a single day.
type DailyHours struct {
	Date  time.Time
	Hours float64
}

// HabitBreakdown represents hours for a single habit in a period.
type HabitBreakdown struct {
	HabitID   int
	HabitName string
	Color     string
	Hours     float64
}

// HabitWeekData holds per-day hours for a single habit over 7 days.
type HabitWeekData struct {
	HabitID   int
	HabitName string
	Color     string
	Daily     [7]float64 // index 0=Mon, 1=Tue, ..., 6=Sun
}

// EffectiveDate returns the "logical" date for a given time, where the day
// boundary is at 4 AM instead of midnight. A session at 2 AM on April 4 is
// considered to belong to April 3.
func EffectiveDate(t time.Time) time.Time {
	return common.StudyDay(t)
}

// MondayOfWeek returns the Monday of the current ISO week offset by n weeks.
// 0 = current week, -1 = last week, etc. Uses the 4 AM day boundary.
func MondayOfWeek(offset int) time.Time {
	now := time.Now().Local()
	today := EffectiveDate(now)
	wd := today.Weekday()
	daysSinceMonday := int(wd) - 1
	if daysSinceMonday < 0 {
		daysSinceMonday = 6 // Sunday
	}
	return today.AddDate(0, 0, -daysSinceMonday+(offset*7))
}

// fetchAllSessions retrieves all sessions, newest first, for aggregate queries.
func (c *Client) fetchAllSessions() ([]apiSession, error) {
	if c.local != nil {
		return c.local.sessions()
	}
	rows, err := c.readTable("sessions", "user_id", "id", "*,habits(name,color)")
	if err != nil {
		return nil, err
	}
	sessions, err := decodeRows[apiSession](rows)
	slices.SortStableFunc(sessions, func(a, b apiSession) int { return b.StartTime.Compare(a.StartTime) })
	return sessions, err
}

// TodayHours returns total hours studied today (day starts at 4 AM).
func (c *Client) TodayHours() (float64, error) {
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return 0, err
	}

	now := time.Now().Local()
	today := EffectiveDate(now)
	var totalSeconds float64

	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if sessionDate.Equal(today) {
			totalSeconds += float64(s.ActualSeconds)
		}
	}
	return totalSeconds / 3600.0, nil
}

// WeekHours returns total hours studied this week (Mon-Sun, day starts at 4 AM).
func (c *Client) WeekHours() (float64, error) {
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return 0, err
	}

	monday := MondayOfWeek(0)
	var totalSeconds float64

	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if !sessionDate.Before(monday) {
			totalSeconds += float64(s.ActualSeconds)
		}
	}
	return totalSeconds / 3600.0, nil
}

// AllTimeHours returns total hours studied ever.
func (c *Client) AllTimeHours() (float64, error) {
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return 0, err
	}

	var totalSeconds float64
	for _, s := range sessions {
		totalSeconds += float64(s.ActualSeconds)
	}
	return totalSeconds / 3600.0, nil
}

// DailyHoursRange returns hours per day for the last N days (day starts at 4 AM).
func (c *Client) DailyHoursRange(days int) ([]DailyHours, error) {
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}

	now := time.Now().Local()
	today := EffectiveDate(now)
	startDate := today.AddDate(0, 0, -(days - 1))

	// Build a map of date -> total seconds
	hoursMap := make(map[string]float64)
	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if !sessionDate.Before(startDate) && !sessionDate.After(today) {
			dateStr := sessionDate.Format("2006-01-02")
			hoursMap[dateStr] += float64(s.ActualSeconds)
		}
	}

	// Fill in all days
	result := make([]DailyHours, days)
	for i := 0; i < days; i++ {
		d := today.AddDate(0, 0, -(days - 1 - i))
		dateStr := d.Format("2006-01-02")
		result[i] = DailyHours{
			Date:  d,
			Hours: hoursMap[dateStr] / 3600.0,
		}
	}
	return result, nil
}

// WeekDailyHours returns hours for Mon-Sun of the given week offset.
// offset 0 = current week, -1 = last week, etc. Index 0=Mon, 6=Sun.
func (c *Client) WeekDailyHours(offset int) ([]float64, error) {
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}

	monday := MondayOfWeek(offset)
	sunday := monday.AddDate(0, 0, 6)

	hoursMap := make(map[string]float64)
	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if !sessionDate.Before(monday) && !sessionDate.After(sunday) {
			dateStr := sessionDate.Format("2006-01-02")
			hoursMap[dateStr] += float64(s.ActualSeconds)
		}
	}

	result := make([]float64, 7)
	for i := 0; i < 7; i++ {
		d := monday.AddDate(0, 0, i)
		result[i] = hoursMap[d.Format("2006-01-02")] / 3600.0
	}
	return result, nil
}

// TodayHoursByHabit returns hours per habit for today.
func (c *Client) TodayHoursByHabit() ([]HabitBreakdown, error) {
	habits, err := c.ListHabits()
	if err != nil {
		return nil, err
	}

	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}

	now := time.Now().Local()
	today := EffectiveDate(now)

	// Accumulate seconds per habit
	habitSeconds := make(map[int]float64)
	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if sessionDate.Equal(today) {
			habitSeconds[s.HabitID] += float64(s.ActualSeconds)
		}
	}

	// Build result for all non-archived habits
	var result []HabitBreakdown
	for _, h := range habits {
		result = append(result, HabitBreakdown{
			HabitID:   h.ID,
			HabitName: h.Name,
			Color:     h.Color,
			Hours:     habitSeconds[h.ID] / 3600.0,
		})
	}
	return result, nil
}

// WeekDailyByHabit returns per-habit hours for Mon-Sun of the given week offset.
func (c *Client) WeekDailyByHabit(offset int) (map[int]HabitWeekData, error) {
	habits, err := c.ListHabits()
	if err != nil {
		return nil, err
	}

	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}

	monday := MondayOfWeek(offset)
	sunday := monday.AddDate(0, 0, 6)

	result := make(map[int]HabitWeekData)

	// Initialize all habits in result
	for _, h := range habits {
		result[h.ID] = HabitWeekData{
			HabitID:   h.ID,
			HabitName: h.Name,
			Color:     h.Color,
		}
	}

	// Accumulate session seconds into days
	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if !sessionDate.Before(monday) && !sessionDate.After(sunday) {
			hw := result[s.HabitID]
			if hw.HabitName == "" {
				// Session for an archived/deleted habit; skip
				continue
			}
			dayIdx := int(sessionDate.Sub(monday).Hours() / 24)
			if dayIdx >= 0 && dayIdx < 7 {
				hw.Daily[dayIdx] += float64(s.ActualSeconds) / 3600.0
			}
			result[s.HabitID] = hw
		}
	}

	return result, nil
}

// HabitBreakdownForPeriod returns hours per habit for the last N days.
func (c *Client) HabitBreakdownForPeriod(days int) ([]HabitBreakdown, error) {
	habits, err := c.ListHabits()
	if err != nil {
		return nil, err
	}

	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}

	now := time.Now().Local()
	today := EffectiveDate(now)
	startDate := today.AddDate(0, 0, -days)

	// Accumulate seconds per habit
	habitSeconds := make(map[int]float64)
	for _, s := range sessions {
		sessionDate := EffectiveDate(s.StartTime.Local())
		if sessionDate.After(startDate) && !sessionDate.After(today) {
			habitSeconds[s.HabitID] += float64(s.ActualSeconds)
		}
	}

	// Build result for habits that have data
	var result []HabitBreakdown
	for _, h := range habits {
		secs := habitSeconds[h.ID]
		if secs > 0 {
			result = append(result, HabitBreakdown{
				HabitID:   h.ID,
				HabitName: h.Name,
				Color:     h.Color,
				Hours:     secs / 3600.0,
			})
		}
	}

	// Sort by hours descending
	sort.Slice(result, func(i, j int) bool {
		return result[i].Hours > result[j].Hours
	})

	return result, nil
}

// GetLeeway fetches the leeway_days_per_week setting from Supabase.
func (c *Client) GetLeeway() (int, error) {
	if c.local != nil {
		p, err := c.local.profile()
		return p.LeewayPerWeek, err
	}
	data, err := c.doRequest("GET", "/rest/v1/user_settings?select=leeway_days_per_week", nil, map[string]string{
		"Accept": "application/vnd.pgrst.object+json",
	})
	if err != nil {
		return 0, err
	}
	var row struct {
		Leeway int `json:"leeway_days_per_week"`
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return 0, err
	}
	return row.Leeway, nil
}

// SetLeeway upserts the leeway_days_per_week setting in Supabase.
func (c *Client) SetLeeway(leeway int) error {
	if c.local != nil {
		return c.local.saveProfile(map[string]interface{}{"leeway_days_per_week": leeway})
	}
	body := map[string]interface{}{
		"leeway_days_per_week": leeway,
		"updated_at":           time.Now().UTC().Format(time.RFC3339),
	}
	_, err := c.doRequest("POST", "/rest/v1/user_settings", body, map[string]string{
		"Prefer": "resolution=merge-duplicates",
	})
	return err
}

// --- Live timer state (cross-device sync) ---
//
// live_state is a single row per user (RLS scopes PATCH to the caller's row).
// Writers only touch it on state transitions (anchor model): consumers derive
// the live clock from started_at + elapsed_base_seconds + wall time, so there
// are no per-second writes. See the add_live_state migration for the contract.

// liveStateFilter returns the PostgREST row filter for live_state writes. The
// project's Postgres runs with pg_safeupdate, which rejects any UPDATE that has
// no WHERE clause ("UPDATE requires a WHERE clause"), so an unfiltered PATCH —
// even though RLS already scopes it to the caller's single row — fails with 400.
// We filter by the caller's own user_id. Callers must skip the write when userID
// is empty (see the guards in the live_state writers) so we never emit an
// all-rows predicate that would lean on RLS alone to stay owner-scoped.
func (c *Client) liveStateFilter() string {
	return "?user_id=eq." + c.userID
}

// apiLiveState mirrors the live_state row as returned by PostgREST (nullable
// columns are pointers so a null started_at/habit_id decodes cleanly).
type apiLiveState struct {
	State              string     `json:"state"`
	HabitID            *int       `json:"habit_id"`
	PlannedMinutes     int        `json:"planned_minutes"`
	StartedAt          *time.Time `json:"started_at"`
	ElapsedBaseSeconds int        `json:"elapsed_base_seconds"`
	Source             string     `json:"source"`
	Active             bool       `json:"active"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// GetLiveState reads the caller's single live_state row so the terminal can
// display a run started on another device. Returns nil (no error) when the
// userID is unknown. Filters by user_id rather than relying on RLS alone, to
// match the writers.
func (c *Client) GetLiveState() (*common.LiveState, error) {
	if c.local != nil || c.userID == "" {
		return nil, nil
	}
	data, err := c.doRequest("GET", "/rest/v1/live_state"+c.liveStateFilter(), nil, map[string]string{
		"Accept": "application/vnd.pgrst.object+json",
	})
	if err != nil {
		return nil, err
	}
	var row apiLiveState
	if err := json.Unmarshal(data, &row); err != nil {
		return nil, fmt.Errorf("decoding live_state: %w", err)
	}
	ls := &common.LiveState{
		State:              row.State,
		PlannedMinutes:     row.PlannedMinutes,
		ElapsedBaseSeconds: row.ElapsedBaseSeconds,
		Source:             row.Source,
		Active:             row.Active,
		UpdatedAt:          row.UpdatedAt,
	}
	if row.HabitID != nil {
		ls.HabitID = *row.HabitID
	}
	if row.StartedAt != nil {
		ls.StartedAt = row.StartedAt.Local()
	}
	return ls, nil
}

// StartLiveState upserts the live_state row at the start of a run.
func (c *Client) StartLiveState(habitID, plannedMinutes int, startedAt time.Time) error {
	return c.PutLiveState("running", habitID, plannedMinutes, startedAt, 0)
}

// PutLiveState upserts the whole live_state row of a run that is counting.
func (c *Client) PutLiveState(state string, habitID, plannedMinutes int, startedAt time.Time, elapsedBase int) error {
	if c.local != nil {
		return nil // offline: there is no one to show the timer to
	}
	body := map[string]interface{}{
		"state":                state,
		"habit_id":             habitID,
		"planned_minutes":      plannedMinutes,
		"started_at":           startedAt.UTC().Format(time.RFC3339),
		"elapsed_base_seconds": elapsedBase,
		"source":               "terminal",
		"active":               true,
		"updated_at":           time.Now().UTC().Format(time.RFC3339),
	}
	_, err := c.doRequest("POST", "/rest/v1/live_state", body, map[string]string{
		"Prefer": "resolution=merge-duplicates",
	})
	return err
}

// PatchLiveState updates the row on a transition (pause/resume/overtime).
// startedAt is nil for paused (the anchor is cleared and elapsedBase is frozen).
func (c *Client) PatchLiveState(state string, startedAt *time.Time, elapsedBase int) error {
	if c.userID == "" || c.local != nil {
		return nil // best-effort; never emit an unscoped (all-rows) UPDATE
	}
	body := map[string]interface{}{
		"state":                state,
		"elapsed_base_seconds": elapsedBase,
		"active":               state != "idle",
		"updated_at":           time.Now().UTC().Format(time.RFC3339),
	}
	if startedAt != nil {
		body["started_at"] = startedAt.UTC().Format(time.RFC3339)
	} else {
		body["started_at"] = nil
	}
	_, err := c.doRequest("PATCH", "/rest/v1/live_state"+c.liveStateFilter(), body, nil)
	return err
}

// HeartbeatLiveState bumps updated_at so a running row isn't treated as stale.
func (c *Client) HeartbeatLiveState() error {
	if c.userID == "" || c.local != nil {
		return nil // best-effort; never emit an unscoped (all-rows) UPDATE
	}
	body := map[string]interface{}{
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}
	_, err := c.doRequest("PATCH", "/rest/v1/live_state"+c.liveStateFilter(), body, nil)
	return err
}

// ClearLiveState marks the run finished (idle/inactive). A phone's stays.
func (c *Client) ClearLiveState() error {
	if c.userID == "" || c.local != nil {
		return nil // best-effort; never emit an unscoped (all-rows) UPDATE
	}
	body := map[string]interface{}{
		"state":                "idle",
		"active":               false,
		"started_at":           nil,
		"elapsed_base_seconds": 0,
		"updated_at":           time.Now().UTC().Format(time.RFC3339),
	}
	_, err := c.doRequest("PATCH", "/rest/v1/live_state"+c.liveStateFilter()+"&source=eq.terminal", body, nil)
	return err
}

// --- Todo types and methods ---

type apiTodo struct {
	ID            int        `json:"id"`
	Text          string     `json:"text"`
	Completed     bool       `json:"completed"`
	EffectiveDate string     `json:"effective_date"` // YYYY-MM-DD
	CreatedAt     time.Time  `json:"created_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
}

func (a apiTodo) toCommon() (common.Todo, error) {
	day, err := time.ParseInLocation("2006-01-02", a.EffectiveDate, time.Local)
	if err != nil {
		return common.Todo{}, fmt.Errorf("parsing effective_date %q: %w", a.EffectiveDate, err)
	}
	return common.Todo{
		ID:            a.ID,
		Text:          a.Text,
		Completed:     a.Completed,
		EffectiveDate: day,
		CreatedAt:     a.CreatedAt,
		CompletedAt:   a.CompletedAt,
	}, nil
}

// ListTodos returns the user's todos for the given effective date (a date-only
// time.Time, typically from EffectiveDate(time.Now())).
func (c *Client) ListTodos(date time.Time) ([]common.Todo, error) {
	if c.local != nil {
		return c.local.listTodos(date)
	}
	dateStr := date.Format("2006-01-02")
	path := fmt.Sprintf("/rest/v1/todos?effective_date=eq.%s&order=created_at.asc", dateStr)
	data, err := c.doRequest("GET", path, nil, nil)
	if err != nil {
		return nil, err
	}

	var rows []apiTodo
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decoding todos: %w", err)
	}

	todos := make([]common.Todo, 0, len(rows))
	for _, r := range rows {
		t, err := r.toCommon()
		if err != nil {
			return nil, err
		}
		todos = append(todos, t)
	}
	return todos, nil
}

// AddTodo creates a new todo for today's effective date and returns the created row.
func (c *Client) AddTodo(text string) (common.Todo, error) {
	if c.local != nil {
		return c.local.addTodo(text)
	}
	today := EffectiveDate(time.Now().Local())
	body := map[string]interface{}{
		"text":           text,
		"effective_date": today.Format("2006-01-02"),
	}
	headers := map[string]string{"Prefer": "return=representation"}
	data, err := c.doRequest("POST", "/rest/v1/todos", body, headers)
	if err != nil {
		return common.Todo{}, err
	}

	var rows []apiTodo
	if err := json.Unmarshal(data, &rows); err != nil {
		return common.Todo{}, fmt.Errorf("decoding created todo: %w", err)
	}
	if len(rows) == 0 {
		return common.Todo{}, fmt.Errorf("no todo returned after insert")
	}
	return rows[0].toCommon()
}

// ToggleTodo flips a todo's completed state. When marking complete it sets
// completed_at = now(); when un-marking it clears completed_at.
func (c *Client) ToggleTodo(id int, completed bool) error {
	if c.local != nil {
		return c.local.setTodo(id, func(t *apiTodo) {
			t.Completed, t.CompletedAt = completed, nil
			if completed {
				now := time.Now().UTC()
				t.CompletedAt = &now
			}
		})
	}
	body := map[string]interface{}{
		"completed": completed,
	}
	if completed {
		body["completed_at"] = time.Now().UTC().Format(time.RFC3339)
	} else {
		body["completed_at"] = nil
	}
	path := fmt.Sprintf("/rest/v1/todos?id=eq.%d", id)
	return c.change(path, body, nil)
}

// EditTodo replaces a todo's text.
func (c *Client) EditTodo(id int, text string) error {
	if c.local != nil {
		return c.local.setTodo(id, func(t *apiTodo) { t.Text = text })
	}
	body := map[string]interface{}{"text": text}
	path := fmt.Sprintf("/rest/v1/todos?id=eq.%d", id)
	return c.change(path, body, nil)
}

// DeleteTodo removes a todo permanently.
func (c *Client) DeleteTodo(id int) error {
	if c.local != nil {
		return c.local.deleteTodo(id)
	}
	path := fmt.Sprintf("/rest/v1/todos?id=eq.%d", id)
	_, err := c.doRequest("DELETE", path, nil, nil)
	return err
}
