package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// APIError is a non-2xx reply from Supabase. A 4xx means the server refused
// the request (bad data, a broken rule); retrying it will not help.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d: %s", e.Status, e.Body)
}

// A timed session is safe on this computer before anything is sent:
// KeepSessions writes it to the queue (the pending file), and SendPending
// posts what is queued. A row the server refuses for good moves to the refused
// file, and is queued again at the next start (RequeueRefused).

// outboxMu and sendMu do within this process what the file locks of the outbox
// do between windows, for a file system that cannot lock. outboxMu guards a
// read-change-write of the file and is never held during a network call; sendMu
// is held for a whole upload.
var outboxMu, sendMu sync.Mutex

// outboxPath is one file per account (the JWT subject), so sessions kept
// offline are only ever sent as the user who recorded them, even if someone
// else logs in on this computer in between.
func outboxPath(userID string) (string, error) {
	if userID == "" || strings.ContainsAny(userID, `/\.`) {
		return "", errors.New("no signed-in user for the offline outbox")
	}
	if outboxDirOverride != "" {
		return filepath.Join(outboxDirOverride, "pending_sessions_"+userID+".json"), nil
	}
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pending_sessions_"+userID+".json"), nil
}

// outboxDirOverride lets tests point the outbox at a temporary folder.
var outboxDirOverride string

// withOutbox runs fn on the queued rows while no other window changes them.
func withOutbox(userID string, fn func(rows []map[string]interface{}) error) error {
	path, err := outboxPath(userID)
	if err != nil {
		return err
	}
	outboxMu.Lock()
	defer outboxMu.Unlock()
	lock, err := lockFile(lockPath(path, ".lock"))
	if err != nil {
		return err
	}
	defer lock.Unlock()
	rows, err := readOutbox(userID)
	if err != nil {
		return err
	}
	return fn(rows)
}

// readOutbox reads the queued rows. A damaged file is set aside under another
// name, and the queue starts empty again, so that new sessions are still kept.
// Call it under the outbox lock (withOutbox).
func readOutbox(userID string) ([]map[string]interface{}, error) {
	path, err := outboxPath(userID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, setAsideDamaged(path)
	}
	return rows, nil
}

// setAsidePaths are the damaged files set aside and not yet reported. They are
// guarded by outboxMu, which every reader of the queue holds (withOutbox).
var setAsidePaths []string

func takeSetAside() []string {
	outboxMu.Lock()
	defer outboxMu.Unlock()
	paths := setAsidePaths
	setAsidePaths = nil
	return paths
}

// setAsideDamaged renames path to <name>.damaged-<date-time>.json, never over
// an earlier one.
func setAsideDamaged(path string) error {
	base := lockPath(path, ".damaged-"+time.Now().Format("20060102-150405"))
	name := base + ".json"
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.json", base, n)
	}
	if err := renameFile(path, name); err != nil {
		return err
	}
	setAsidePaths = append(setAsidePaths, name)
	return nil
}

func writeOutbox(userID string, rows []map[string]interface{}) error {
	path, err := outboxPath(userID)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, true)
}

// isRetryable reports whether a failed save stays in the queue: no
// connection, a 5xx, or a reply that passes by itself (401, 408, 429). Any
// other reply means the server refuses the row.
func isRetryable(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500 || apiErr.Status == 401 || apiErr.Status == 408 || apiErr.Status == 429
	}
	return true
}

// NewSession is a timed session to be saved. Start is when the timer was
// started, so that saving less than the measured time keeps the session on the
// right day.
type NewSession struct {
	HabitID, PlannedMinutes, ActualSeconds, OvertimeSeconds int
	Completed                                               bool
	Start                                                   time.Time
}

func (s NewSession) row() map[string]interface{} {
	return map[string]interface{}{
		"habit_id":         s.HabitID,
		"planned_minutes":  s.PlannedMinutes,
		"actual_seconds":   s.ActualSeconds,
		"overtime_seconds": s.OvertimeSeconds,
		"completed":        s.Completed,
		"start_time":       s.Start.Format(time.RFC3339),
	}
}

// Refused is a session the server would not take.
type Refused = common.Refused

// PendingResult says what a try at sending the queue did.
type PendingResult struct {
	Sent     int              // saved just now
	Left     int              // still waiting
	Refused  []Refused        // moved to the refused file just now
	SetAside []string         // damaged files set aside since the last report
	Overlaps []common.Overlap // messages about cut sessions not yet seen
	Reason   string           // why the last try failed; "" for no connection
}

// Msg is the result as the app's tabs get it.
func (r PendingResult) Msg() common.PendingMsg {
	return common.PendingMsg{Sent: r.Sent, Left: r.Left, Refused: r.Refused, SetAside: r.SetAside, Overlaps: r.Overlaps, Reason: r.Reason}
}

// slot is what keeps two rows of the queue apart: the subject and the second of
// the start.
type slot struct {
	habit string
	start int64
}

func slotOf(row map[string]interface{}) slot {
	start, _ := row["start_time"].(string)
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return slot{habitOf(row), 0}
	}
	return slot{habitOf(row), t.Unix()}
}

// habitOf is the row's subject id as written in a query. A row read from a
// file holds it as a float64, which fmt prints as 1e+06 from a million on.
func habitOf(row map[string]interface{}) string {
	if f, ok := row["habit_id"].(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(row["habit_id"])
}

// rowKey is the row exactly as the queue holds it.
func rowKey(row map[string]interface{}) string {
	data, _ := json.Marshal(row) // a map of numbers, strings and bools
	return string(data)
}

func rowIndex(rows []map[string]interface{}, key string) int {
	for i := range rows {
		if rowKey(rows[i]) == key {
			return i
		}
	}
	return -1
}

func slotTaken(rows []map[string]interface{}, s slot) bool {
	for _, row := range rows {
		if slotOf(row) == s {
			return true
		}
	}
	return false
}

// withStart is row with another start, written in layout.
func withStart(row map[string]interface{}, start time.Time, layout string) map[string]interface{} {
	out := make(map[string]interface{}, len(row))
	for k, v := range row {
		out[k] = v
	}
	out["start_time"] = start.Format(layout)
	return out
}

// millis writes a start with a fraction of a second: the same moment as the
// whole second a row is queued with, but another row (see marked). Only the
// queue holds it: the server is sent the whole second (see posted).
const millis = "2006-01-02T15:04:05.000Z07:00"

// marked is row as a window other than its own leaves it in the queue just
// before posting it: the start written another way. The window that added it then no longer
// finds the row it wrote, and looks on the server before posting it itself.
func marked(row map[string]interface{}) map[string]interface{} {
	start, _ := row["start_time"].(string)
	t, err := time.Parse(time.RFC3339, start)
	if err != nil || strings.Contains(start, ".") {
		return row
	}
	return withStart(row, t, millis)
}

// posted is the queued row as the server gets it.
func posted(row map[string]interface{}) map[string]interface{} {
	start, _ := row["start_time"].(string)
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return row
	}
	return withStart(row, t, time.RFC3339)
}

// queueState is what a client remembers about the sessions it queued.
type queueState struct {
	mu sync.Mutex
	// fresh holds the rows this client queued and nobody has posted: the only
	// ones posted without looking first.
	fresh map[string]bool
	// moved says where a session went whose start was moved back (see send).
	moved map[slot]slot
	// direct counts the sessions saved without the queue (offline use, or
	// straight to the server), for the next SendPending to report.
	direct int
	// why is what WhyWaiting says.
	why string
}

func (q *queueState) addFresh(rows []map[string]interface{}) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.fresh == nil {
		q.fresh = map[string]bool{}
	}
	for _, row := range rows {
		q.fresh[rowKey(row)] = true
	}
}

// takeFresh reports whether row is this client's own and untried, and counts
// it as tried from now on.
func (q *queueState) takeFresh(row map[string]interface{}) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	key := rowKey(row)
	fresh := q.fresh[key]
	delete(q.fresh, key)
	return fresh
}

func (q *queueState) hasFresh() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.fresh) > 0
}

func (q *queueState) move(from, to slot) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.moved == nil {
		q.moved = map[slot]slot{}
	}
	q.moved[from] = to
}

func (q *queueState) now(s slot) slot {
	q.mu.Lock()
	defer q.mu.Unlock()
	if to, ok := q.moved[s]; ok {
		return to
	}
	return s
}

func (q *queueState) addDirect(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.direct += n
}

func (q *queueState) takeDirect() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := q.direct
	q.direct = 0
	return n
}

// failed remembers why the server did not take or show sessions just now.
func (q *queueState) failed(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.why = waitReason(err)
}

// waitReason is why a session waits after a try failed with err: what the server
// answered, or "" when there was no connection.
func waitReason(err error) string {
	if err == nil || unreachable(err) {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status >= 502 && apiErr.Status <= 504 {
		return "" // a gateway: the server itself did not answer
	}
	if errors.As(err, &apiErr) && Reason(apiErr) == apiErr.Error() { // no message in the reply
		return fmt.Sprintf("server error %d", apiErr.Status)
	}
	return Reason(err)
}

// WhyWaiting is why the last try to send a session failed, "" for no
// connection. It is not kept on disk.
func (c *Client) WhyWaiting() string {
	c.queue.mu.Lock()
	defer c.queue.mu.Unlock()
	return c.queue.why
}

// KeepSessions makes the sessions safe on this computer, all in one write,
// without touching the network: in the queue, or in offline use in the offline
// file. A session with the same subject and start as one already there starts
// a second later, and its Start in sessions is changed to match. Only if the
// local write fails are they posted to the server at once, and the error is
// then the server's.
func (c *Client) KeepSessions(sessions []NewSession) error {
	rows, err := c.keep(sessions)
	if err == nil && rows == nil {
		c.queue.addDirect(len(sessions))
	}
	return err
}

// keep is KeepSessions, returning the rows now in the queue: none when the
// sessions are saved already.
func (c *Client) keep(sessions []NewSession) ([]map[string]interface{}, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	if c.local != nil {
		return nil, c.local.keepSessions(sessions, false)
	}
	var added []map[string]interface{}
	kerr := withOutbox(c.userID, func(rows []map[string]interface{}) error {
		added = nil
		for i := range sessions {
			for slotTaken(rows, slotOf(sessions[i].row())) {
				sessions[i].Start = sessions[i].Start.Add(time.Second)
			}
			row := sessions[i].row()
			rows, added = append(rows, row), append(added, row)
		}
		if err := writeOutbox(c.userID, rows); err != nil {
			return err
		}
		// Before the lock is freed, so no send here sees them as another's.
		c.queue.addFresh(added)
		return nil
	})
	if kerr == nil {
		return added, nil
	}
	body := make([]map[string]interface{}, len(sessions))
	for i, s := range sessions {
		body[i] = s.row()
	}
	var post interface{} = body
	if len(body) == 1 {
		post = body[0]
	}
	if _, err := c.doRequest("POST", "/rest/v1/sessions", post, nil); err != nil {
		return nil, fmt.Errorf("%w (and could not keep it on this computer: %v)", rpcError(err), kerr)
	}
	return nil, nil
}

// PendingSessions returns how many of this user's sessions wait in the queue.
func (c *Client) PendingSessions() int {
	if c.local != nil {
		return 0
	}
	n := 0
	_ = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		n = len(rows)
		return nil
	})
	return n
}

// lockSending keeps every other sender, in this window and in others, off the
// queue until unlock is called. Without wait it gives errLocked when one is at
// work.
func (c *Client) lockSending(wait bool) (unlock func(), err error) {
	path, err := outboxPath(c.userID)
	if err != nil {
		return nil, err
	}
	lock := tryLockFile
	if wait {
		lock = lockFile
		sendMu.Lock()
	} else if !sendMu.TryLock() {
		return nil, errLocked
	}
	l, err := lock(lockPath(path, ".send.lock"))
	if err != nil {
		sendMu.Unlock()
		return nil, err
	}
	return func() {
		l.Unlock()
		sendMu.Unlock()
	}, nil
}

// SendPending posts the queued sessions, each cut to the time that is still
// free (see send). A row this client has just queued is posted without looking
// for it; any other, and every later try, is first looked for on the server, so
// a save whose reply was lost is not stored twice. A row the server refuses
// moves to the refused file. In offline use there is nothing to send.
//
// Only one window uploads at a time. While another does, this does nothing,
// unless it has a session of its own that is not sent yet: then it waits.
// Sessions can be added meanwhile: each row that is done is taken out of the
// file as it is then, not as it was when the upload began.
func (c *Client) SendPending() PendingResult { return c.sendPending(false) }

// SendPendingAfter is SendPending that also waits for an upload under way, in
// this window or another, and then sends what that one left: for when the
// connection has just come back, while an older try may still hang.
func (c *Client) SendPendingAfter() PendingResult { return c.sendPending(true) }

func (c *Client) sendPending(wait bool) PendingResult {
	res := PendingResult{Sent: c.queue.takeDirect()}
	if c.local != nil {
		res.Overlaps = c.OverlapNotes()
		return res
	}
	if c.PendingSessions() > 0 {
		c.sendQueued(&res, wait)
	}
	if res.Left = c.PendingSessions(); res.Left > 0 {
		res.Reason = c.WhyWaiting()
	}
	res.SetAside = takeSetAside()
	res.Overlaps = c.OverlapNotes()
	return res
}

func (c *Client) sendQueued(res *PendingResult, wait bool) {
	unlock, err := c.lockSending(wait || c.queue.hasFresh())
	if err != nil {
		return // another window is sending, or the lock cannot be had
	}
	defer unlock()
	var rows []map[string]interface{}
	if withOutbox(c.userID, func(queued []map[string]interface{}) error {
		rows = queued
		return nil
	}) != nil {
		return
	}
	held := c.unmoved() // read after the queue: what is in it was noted before
	for _, row := range rows {
		if isHeld(row, held) {
			c.queue.failed(errors.New("your offline hours have not finished moving"))
			continue
		}
		c.send(row, func(row map[string]interface{}, err error) {
			switch {
			case err == nil:
				res.Sent++
				_ = removeFromOutbox(c.userID, row) // left behind, it is found on the server
			case isRetryable(err):
				c.queue.failed(err)
			default:
				if r, err := c.refuse(row, Reason(err)); err == nil {
					res.Refused = append(res.Refused, r)
				}
			}
		})
	}
}

// isHeld reports whether row is one of the held sessions, as keepAgain queued
// it: at its start, or a few seconds later where that was taken.
func isHeld(row map[string]interface{}, held map[int]NewSession) bool {
	n := sessionOf(row)
	for _, h := range held {
		later := n.Start.Sub(h.Start)
		if h.HabitID == n.HabitID && h.ActualSeconds == n.ActualSeconds && later >= 0 && later < time.Minute {
			return true
		}
	}
	return false
}

// send tries one queued row. It reads the sessions on the server around it: a
// row that is there already is done, one that is too long or overlaps them is
// replaced in the queue by its pieces, which are sent in its place, and what is
// free is posted. done gets each row this ends with, as the queue holds it, and
// how its try went. Of a row that nothing is free of there is none. Call it
// while holding lockSending.
func (c *Client) send(row map[string]interface{}, done func(map[string]interface{}, error)) {
	fresh, moved := c.queue.takeFresh(row), false
	for refusals := 0; ; {
		n := sessionOf(row)
		others, err := c.stored(n)
		if err != nil {
			done(row, err)
			return
		}
		if !fresh && hasSpan(others, n) {
			done(row, nil)
			return
		}
		pieces, cut, err := c.cutRow(row, n, others)
		if err != nil {
			done(row, err)
			return
		}
		if cut {
			for _, piece := range pieces {
				c.send(piece, done)
			}
			return
		}
		if !fresh {
			next := marked(row)
			if err := replaceInOutbox(c.userID, row, next); err != nil {
				done(row, errors.New(err.Error())) // try again later
				return
			}
			row = next
		}
		fresh = false
		_, err = c.doRequest("POST", "/rest/v1/sessions", posted(row), rulesHeader)
		if overlapRefused(err) && refusals < 3 {
			refusals++ // saved elsewhere since the look: look again
			continue
		}
		ahead := c.clockAhead()
		if !endsInFuture(err) || ahead <= time.Minute {
			done(row, err)
			return
		}
		// This computer's clock is fast. Move the session back by the
		// difference, in the file first, so that a reply lost now does not
		// store it twice. Only when that makes it fit: by this computer's clock
		// it is then over. Otherwise it waits in the queue, and fits later.
		if !moved && !n.Start.IsZero() && !n.Start.Add(seconds(row["actual_seconds"])).After(time.Now().Add(5*time.Minute)) {
			next := withStart(row, n.Start.Add(-ahead.Round(time.Second)), millis)
			if werr := replaceInOutbox(c.userID, row, next); werr != nil {
				done(row, errors.New(werr.Error()))
				return
			}
			c.queue.move(slotOf(row), slotOf(next))
			row, moved = next, true
			continue
		}
		done(row, fmt.Errorf("kept until it fits: %v", Reason(err))) // %v: not a refusal
		return
	}
}

// sessionOf is the session a queued row holds. A start that cannot be read is
// left zero, for the server to refuse.
func sessionOf(row map[string]interface{}) NewSession {
	start, _ := time.Parse(time.RFC3339, fmt.Sprint(row["start_time"]))
	return NewSession{
		HabitID:         toInt(row["habit_id"]),
		PlannedMinutes:  toInt(row["planned_minutes"]),
		ActualSeconds:   toInt(row["actual_seconds"]),
		OvertimeSeconds: toInt(row["overtime_seconds"]),
		Completed:       row["completed"] == true,
		Start:           start,
	}
}

func seconds(v interface{}) time.Duration {
	return time.Duration(toInt(v)) * time.Second
}

func endsInFuture(err error) bool {
	return err != nil && strings.Contains(Reason(err), "session ends in the future")
}

// removeFromOutbox takes the first row equal to row out of the queue.
func removeFromOutbox(userID string, row map[string]interface{}) error {
	return withOutbox(userID, func(rows []map[string]interface{}) error {
		if i := rowIndex(rows, rowKey(row)); i >= 0 {
			return writeOutbox(userID, append(rows[:i], rows[i+1:]...))
		}
		return nil
	})
}

// replaceInOutbox changes the queued row old into next.
func replaceInOutbox(userID string, old, next map[string]interface{}) error {
	if rowKey(old) == rowKey(next) {
		return nil
	}
	return withOutbox(userID, func(rows []map[string]interface{}) error {
		if i := rowIndex(rows, rowKey(old)); i >= 0 {
			rows[i] = next
			return writeOutbox(userID, rows)
		}
		return nil
	})
}

// SaveNow keeps one session and sends it, cut like any other to the time that
// is free. kept means it still waits for the network. When the server refuses
// it, it is taken off this computer again and err is the server's reason.
func (c *Client) SaveNow(s NewSession) (kept bool, err error) {
	one := []NewSession{s}
	rows, err := c.keep(one)
	if err != nil || rows == nil {
		return false, err
	}
	unlock, err := c.lockSending(true)
	if err != nil {
		return true, nil
	}
	defer unlock()
	// Another window may have sent or refused it while this one waited.
	at := slotOf(rows[0])
	row, refused := c.find(func(row map[string]interface{}) bool { return slotOf(row) == at })
	if refused != nil {
		_ = withOutbox(c.userID, func([]map[string]interface{}) error {
			return dropRefused(c.userID, slotOf(rows[0]))
		})
		return false, errors.New(refused.Reason)
	}
	if row == nil {
		return false, nil
	}
	return c.sendKept(row)
}

// sendKept sends a row this window has just kept. kept means it still waits for
// the network; a refused one is taken off this computer again and err is the
// server's reason. Call it while holding lockSending.
func (c *Client) sendKept(row map[string]interface{}) (kept bool, err error) {
	c.send(row, func(row map[string]interface{}, failed error) {
		if failed != nil && isRetryable(failed) {
			c.queue.failed(failed)
			kept = true
			return
		}
		_ = removeFromOutbox(c.userID, row)
		if failed != nil {
			err = rpcError(failed)
		}
	})
	return kept, err
}

// Waiting reports whether a session that KeepSessions kept, or a piece of it,
// is still only on this computer: in the queue, or, with refused set, in the
// refused file.
func (c *Client) Waiting(s NewSession) (waiting bool, refused *Refused) {
	if c.local != nil {
		return false, nil
	}
	at := c.queue.now(slotOf(s.row()))
	row, refused := c.find(func(row map[string]interface{}) bool {
		r := slotOf(row)
		return r.habit == at.habit && r.start >= at.start && r.start < at.start+int64(s.ActualSeconds)
	})
	return row != nil || refused != nil, refused
}

// find looks up a row in the queue and in the refused file.
func (c *Client) find(match func(map[string]interface{}) bool) (queued map[string]interface{}, refused *Refused) {
	_ = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		for _, row := range rows {
			if match(row) {
				queued = row
				return nil
			}
		}
		entries, err := readRefused(c.userID)
		for _, e := range entries {
			if match(e.Row) {
				r := e.refused()
				refused = &r
			}
		}
		return err
	})
	return queued, refused
}

// --- the refused file ---

// refusedRow is one entry of refused_sessions_<user>.json.
type refusedRow struct {
	Row    map[string]interface{} `json:"row"`
	Reason string                 `json:"reason"`
	At     time.Time              `json:"at"`
}

func (e refusedRow) refused() Refused {
	start, _ := time.Parse(time.RFC3339, fmt.Sprint(e.Row["start_time"]))
	return Refused{Start: start.Local(), Seconds: toInt(e.Row["actual_seconds"]), Reason: e.Reason}
}

func refusedPath(userID string) (string, error) {
	path, err := outboxPath(userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "refused_sessions_"+userID+".json"), nil
}

// readRefused, writeRefused and dropRefused are used under the outbox lock
// (withOutbox), which guards both files.
func readRefused(userID string) ([]refusedRow, error) {
	path, err := refusedPath(userID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []refusedRow
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, setAsideDamaged(path)
	}
	return entries, nil
}

func writeRefused(userID string, entries []refusedRow) error {
	path, err := refusedPath(userID)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, true)
}

func dropRefused(userID string, s slot) error {
	entries, err := readRefused(userID)
	if err != nil {
		return err
	}
	keep := entries[:0]
	for _, e := range entries {
		if slotOf(e.Row) != s {
			keep = append(keep, e)
		}
	}
	return writeRefused(userID, keep)
}

// refuse moves a queued row to the refused file: written there first, so that
// it is never in neither.
func (c *Client) refuse(row map[string]interface{}, reason string) (Refused, error) {
	entry := refusedRow{Row: row, Reason: reason, At: time.Now()}
	err := withOutbox(c.userID, func(rows []map[string]interface{}) error {
		entries, err := readRefused(c.userID)
		if err != nil {
			return err
		}
		if err := writeRefused(c.userID, append(entries, entry)); err != nil {
			return err
		}
		if i := rowIndex(rows, rowKey(row)); i >= 0 {
			return writeOutbox(c.userID, append(rows[:i], rows[i+1:]...))
		}
		return nil
	})
	return entry.refused(), err
}

// RequeueRefused puts the refused sessions back in the queue, to be tried once
// more. The app does this at each start.
func (c *Client) RequeueRefused() error {
	if c.local != nil {
		return nil
	}
	return withOutbox(c.userID, func(rows []map[string]interface{}) error {
		entries, err := readRefused(c.userID)
		if err != nil || len(entries) == 0 {
			return err
		}
	entry:
		for _, e := range entries {
			row := e.Row
			for _, queued := range rows {
				// Already back: a window stopped between the two writes.
				if rowKey(marked(queued)) == rowKey(marked(row)) {
					continue entry
				}
			}
			start, err := time.Parse(time.RFC3339, fmt.Sprint(row["start_time"]))
			for err == nil && slotTaken(rows, slotOf(row)) {
				start = start.Add(time.Second)
				row = withStart(row, start, time.RFC3339)
			}
			rows = append(rows, row)
		}
		if err := writeOutbox(c.userID, rows); err != nil {
			return err
		}
		return writeRefused(c.userID, nil)
	})
}
