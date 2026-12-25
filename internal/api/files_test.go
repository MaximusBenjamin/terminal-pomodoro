package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Several windows are several processes, so these tests start the test program
// again as another window. HOME (a temporary folder, see offlineHome) is
// inherited, so every window uses the same data folder.

const (
	helperRole = "TPOM_TEST_ROLE"
	deadURL    = "http://127.0.0.1:1" // a window that has no internet
)

type window struct {
	cmd *exec.Cmd
	out *bufio.Reader
	log bytes.Buffer
}

// startWindow starts another process that plays role (see TestHelperProcess).
func startWindow(t *testing.T, role string, env ...string) *window {
	t.Helper()
	w := &window{cmd: exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "-test.timeout=2m")}
	w.cmd.Env = append(append(os.Environ(), helperRole+"="+role), env...)
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	w.cmd.Stderr = &w.log
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.out = bufio.NewReader(out)
	t.Cleanup(func() { w.kill() })
	return w
}

// line waits for the window to print a line.
func (w *window) line(t *testing.T) string {
	t.Helper()
	s, err := w.out.ReadString('\n')
	if err != nil {
		t.Fatalf("the other window stopped: %v %s", err, w.log.String())
	}
	return strings.TrimSpace(s)
}

func (w *window) kill() {
	if w.cmd.ProcessState == nil {
		_ = w.cmd.Process.Kill()
		_, _ = io.Copy(io.Discard, w.out)
		_ = w.cmd.Wait()
	}
}

// wait waits for the window to end by itself.
func (w *window) wait(t *testing.T) {
	t.Helper()
	rest, _ := io.ReadAll(w.out)
	if err := w.cmd.Wait(); err != nil {
		t.Errorf("another window failed: %v\n%s%s", err, rest, w.log.String())
	}
}

func windowClient(url string) *Client {
	return &Client{baseURL: url, userID: "user-a", httpClient: &http.Client{Timeout: 30 * time.Second}}
}

func pendingRow(habit, n int) map[string]interface{} {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(habit*1000+n) * time.Minute)
	return map[string]interface{}{
		"habit_id": habit, "planned_minutes": 25, "actual_seconds": 60,
		"overtime_seconds": 0, "completed": false, "start_time": start.Format(time.RFC3339),
	}
}

// TestHelperProcess is not a test: it is what another window does.
func TestHelperProcess(t *testing.T) {
	role := os.Getenv(helperRole)
	if role == "" {
		return
	}
	switch role {
	case "upload":
		if _, err := windowClient(os.Getenv("TPOM_TEST_URL")).FlushPendingSessions(); err != nil {
			t.Fatal(err)
		}
	case "add": // 50 sessions to the pending file and 50 to the offline file
		worker, _ := strconv.Atoi(os.Getenv("TPOM_TEST_WORKER"))
		habit, _ := strconv.Atoi(os.Getenv("TPOM_TEST_HABIT"))
		c := windowClient(deadURL)
		off, err := NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 50; i++ {
			if err := c.insertSession(pendingRow(worker, i)); !errors.Is(err, ErrQueued) {
				t.Errorf("pending session %d: %v", i, err)
			}
			start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(worker*1000+i) * time.Minute)
			if err := off.CreateSession(habit, 25, 60, 0, false, start); err != nil {
				t.Errorf("offline session %d: %v", i, err)
			}
		}
	case "hold":
		if _, err := lockFile(os.Getenv("TPOM_TEST_LOCK")); err != nil {
			t.Fatal(err)
		}
		fmt.Println("locked")
		time.Sleep(time.Minute)
	case "read": // reads the offline file until told to stop
		off, err := NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("reading")
		reads, failed := 0, 0
		for {
			if _, err := os.Stat(os.Getenv("TPOM_TEST_STOP")); err == nil {
				break
			}
			if _, err := off.GetProfile(); err != nil {
				failed++
			}
			reads++
		}
		fmt.Printf("%d reads, %d failed\n", reads, failed)
	case "save": // saves the offline file 300 times
		off, err := NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 300; i++ {
			if err := off.SaveProfile(map[string]interface{}{"daily_goal_minutes": i}); err != nil {
				t.Errorf("save %d: %v", i, err)
			}
		}
	case "replace": // replaces a file 200 times, without a lock
		data := bytes.Repeat([]byte(os.Getenv("TPOM_TEST_LETTER")), 100_000)
		for i := 0; i < 200; i++ {
			if err := writeFileAtomic(os.Getenv("TPOM_TEST_PATH"), data, false); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		}
	case "write": // writes the offline file until killed
		c, err := NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; ; i++ {
			if err := c.SaveProfile(map[string]interface{}{"daily_goal_minutes": i}); err != nil {
				t.Fatal(err)
			}
			if i == 1 {
				fmt.Println("writing")
			}
		}
	}
}

// B22.1: what window B adds while window A uploads stays in the queue.
func TestB22UploadKeepsASessionAddedMeanwhile(t *testing.T) {
	offlineHome(t)
	posting, release := make(chan struct{}, 8), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte("[]"))
			return
		}
		posting <- struct{}{}
		<-release
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	if err := writeOutbox("user-a", []map[string]interface{}{pendingRow(1, 0)}); err != nil {
		t.Fatal(err)
	}
	a := startWindow(t, "upload", "TPOM_TEST_URL="+srv.URL)
	select {
	case <-posting:
	case <-time.After(30 * time.Second):
		t.Fatal("window A never uploaded")
	}

	added := make(chan error, 1)
	go func() { added <- windowClient(deadURL).insertSession(pendingRow(2, 0)) }()
	select {
	case err := <-added:
		if !errors.Is(err, ErrQueued) {
			t.Fatalf("window B: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("window B waited for window A's upload: a lock is held during a network call")
	}
	close(release)
	a.wait(t)

	rows, err := readOutbox("user-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["habit_id"] != float64(2) {
		t.Errorf("queue after A's upload: %v, want only the session B added", rows)
	}
}

// B22.2: 8 windows each add 50 sessions to the pending file and to
// offline.json while another uploads, over a server that fails at random. All
// 400 of each arrive exactly once.
func TestB22ManyWindowsNothingLostOrSentTwice(t *testing.T) {
	offlineHome(t)
	off, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	habit, err := off.AddHabit("maths", "#fff")
	if err != nil {
		t.Fatal(err)
	}

	const seed = 22
	var mu sync.Mutex
	rng := rand.New(rand.NewSource(seed))
	arrived := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "GET" { // is it there already?
			var stored []map[string]interface{}
			for n := 1; n <= 8; n++ {
				for i := 0; i < 50; i++ {
					if row := pendingRow(n, i); arrived[fmt.Sprint(row["habit_id"])+" "+fmt.Sprint(row["start_time"])] > 0 {
						stored = append(stored, row)
					}
				}
			}
			writeSessions(w, r.URL.Query(), stored, nil)
			return
		}
		var row map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
			w.WriteHeader(400)
			return
		}
		key := fmt.Sprint(row["habit_id"]) + " " + fmt.Sprint(row["start_time"])
		switch p := rng.Intn(20); {
		case p == 0: // refused for now
			w.WriteHeader(http.StatusTooManyRequests)
		case p == 1: // lost on the way
			w.WriteHeader(http.StatusInternalServerError)
		case p == 2: // stored, but the reply is lost
			arrived[key]++
			w.WriteHeader(http.StatusBadGateway)
		default:
			arrived[key]++
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer srv.Close()

	var windows []*window
	for n := 1; n <= 8; n++ {
		windows = append(windows, startWindow(t, "add",
			fmt.Sprintf("TPOM_TEST_WORKER=%d", n), fmt.Sprintf("TPOM_TEST_HABIT=%d", habit)))
	}
	adding := make(chan struct{})
	go func() {
		defer close(adding)
		for _, w := range windows {
			w.wait(t)
		}
	}()

	up := windowClient(srv.URL)
	deadline := time.Now().Add(90 * time.Second)
	for done := false; time.Now().Before(deadline); {
		select {
		case <-adding:
			done = true
		default:
		}
		_, _ = up.FlushPendingSessions() // failures are tried again
		if done && up.PendingSessions() == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	<-adding

	mu.Lock()
	defer mu.Unlock()
	lost, twice := 0, 0
	for n := 1; n <= 8; n++ {
		for i := 0; i < 50; i++ {
			row := pendingRow(n, i)
			switch got := arrived[fmt.Sprint(row["habit_id"])+" "+fmt.Sprint(row["start_time"])]; {
			case got == 0:
				lost++
			case got > 1:
				twice++
			}
		}
	}
	if lost > 0 || twice > 0 || len(arrived) > 400 {
		t.Errorf("pending file, seed %d: of 400 sessions %d lost, %d sent twice, %d arrived", seed, lost, twice, len(arrived))
	}
	if n := up.PendingSessions(); n != 0 {
		t.Errorf("%d sessions still queued", n)
	}

	data, err := os.ReadFile(off.local.path)
	if err != nil {
		t.Fatal(err)
	}
	var d offlineData
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatalf("offline file: %v", err)
	}
	starts, ids := map[time.Time]bool{}, map[int]bool{}
	for _, s := range d.Sessions {
		starts[s.StartTime], ids[s.ID] = true, true
	}
	if len(d.Sessions) != 400 || len(starts) != 400 || len(ids) != 400 {
		t.Errorf("offline.json: %d sessions, %d different starts, %d different ids, want 400 of each", len(d.Sessions), len(starts), len(ids))
	}
}

// B22: two signed-in windows that start together move the offline hours once.
func TestB22TwoWindowsMoveTheOfflineHoursOnce(t *testing.T) {
	offlineHome(t)
	off, _ := NewOfflineClient()
	maths, _ := off.AddHabit("maths", "#fff")
	if err := off.CreateSession(maths, 50, 3600, 0, true, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/rest/v1/habits":
			w.Write([]byte(`[{"id":7,"name":"maths"}]`))
		case r.Method == "GET" && r.URL.Path == "/rest/v1/sessions":
			w.Write([]byte(`[]`))
		case r.Method == "POST":
			time.Sleep(300 * time.Millisecond)
			mu.Lock()
			posts++
			mu.Unlock()
			w.WriteHeader(201)
		default:
			w.Write([]byte(`{"setup_done":true}`))
		}
	}))
	defer srv.Close()

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := windowClient(srv.URL).UploadOffline(); err != nil {
				t.Errorf("upload: %v", err)
			}
		}()
	}
	wg.Wait()
	if posts != 1 {
		t.Errorf("the sessions were sent %d times, want 1", posts)
	}
}

// B22.3: the lock of a window that is killed is free at once.
func TestB22KilledWindowFreesItsLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "offline.lock")
	w := startWindow(t, "hold", "TPOM_TEST_LOCK="+path)
	if got := w.line(t); got != "locked" {
		t.Fatalf("other window: %q", got)
	}
	if l, err := tryLockFile(path); !errors.Is(err, errLocked) {
		if err == nil {
			l.Unlock()
		}
		t.Fatalf("tryLockFile while another window holds it: %v, want errLocked", err)
	}

	got := make(chan error, 1)
	go func() {
		l, err := lockFile(path)
		if err == nil {
			l.Unlock()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("lockFile did not wait for the other window: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	killed := time.Now()
	w.kill()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("lock taken %v after the kill", time.Since(killed))
	case <-time.After(time.Second):
		t.Fatal("the lock was still taken a second after its owner was killed")
	}
	l, err := tryLockFile(path)
	if err != nil {
		t.Fatalf("after Unlock: %v", err)
	}
	l.Unlock()
}

// B22.4: killed while writing, 200 times, the file is always complete.
func TestB22KilledWhileWritingLeavesACompleteFile(t *testing.T) {
	offlineHome(t)
	off, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	const todos = 200
	text := strings.Repeat("x", 2000) // about 400 KB, so a write takes a moment
	if err := off.local.update(func(d *offlineData) error {
		for i := 0; i < todos; i++ {
			d.Todos = append(d.Todos, apiTodo{ID: d.newID(), Text: text, EffectiveDate: "2026-01-01"})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	const seed = 224
	rng := rand.New(rand.NewSource(seed))
	for i := 0; i < 200; i++ {
		w := startWindow(t, "write")
		w.line(t)
		time.Sleep(time.Duration(rng.Intn(30000)) * time.Microsecond)
		w.kill()
		data, err := os.ReadFile(off.local.path)
		if err != nil {
			t.Fatalf("kill %d (seed %d): %v", i, seed, err)
		}
		var d offlineData
		if err := json.Unmarshal(data, &d); err != nil || len(d.Todos) != todos {
			t.Fatalf("kill %d (seed %d): %d bytes, %d todos, %v", i, seed, len(data), len(d.Todos), err)
		}
	}
	left, _ := filepath.Glob(off.local.path + ".tmp*")
	t.Logf("200 kills, %d of them left a temporary file behind, so hit a write", len(left))
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.json")
	for _, sync := range []bool{false, true} {
		want := fmt.Sprintf("sync=%v", sync)
		if err := writeFileAtomic(path, []byte(want), sync); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("read %q, want %q", got, want)
		}
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("permission %v, want 0600", info.Mode().Perm())
	}
	// A rename that fails (the target is a folder) leaves no temporary file.
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(dir, "folder"), []byte("x"), true); err == nil {
		t.Error("writing over a folder succeeded")
	}
	if names, _ := os.ReadDir(dir); len(names) != 2 {
		t.Errorf("left in the folder: %v", names)
	}
}

// Two processes replace one file without a lock: every write succeeds and the
// file is always one of the two, whole. It fails if they share a temporary name.
func TestWriteFileAtomicFromTwoProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	if err := writeFileAtomic(path, bytes.Repeat([]byte("a"), 100_000), false); err != nil {
		t.Fatal(err)
	}
	a := startWindow(t, "replace", "TPOM_TEST_PATH="+path, "TPOM_TEST_LETTER=a")
	b := startWindow(t, "replace", "TPOM_TEST_PATH="+path, "TPOM_TEST_LETTER=b")
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.wait(t)
		b.wait(t)
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		case <-time.After(time.Millisecond):
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue // Windows may refuse to open a file while it is replaced
		}
		if len(data) != 100_000 || bytes.Count(data, data[:1]) != len(data) {
			t.Errorf("read a mixed or cut file: %d bytes", len(data))
			break
		}
	}
	<-done
}

// A window that keeps reading the offline file never makes another's save
// fail. Only Windows refuses to replace a file that is being read, so only
// there does this test the retry.
func TestSavingWhileAnotherWindowReads(t *testing.T) {
	offlineHome(t)
	off, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if err := off.local.update(func(d *offlineData) error {
		for i := 0; i < 50; i++ {
			d.Todos = append(d.Todos, apiTodo{ID: d.newID(), Text: strings.Repeat("x", 2000), EffectiveDate: "2026-01-01"})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stop := filepath.Join(t.TempDir(), "stop")
	reader := startWindow(t, "read", "TPOM_TEST_STOP="+stop)
	reader.line(t)
	startWindow(t, "save").wait(t)
	if err := os.WriteFile(stop, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("the other window: " + reader.line(t))
	reader.wait(t)
	if p, err := off.GetProfile(); err != nil || p.DailyGoalMinutes != 300 {
		t.Errorf("after 300 saves: %+v, %v", p, err)
	}
}

// A rename that fails because the file is busy is tried again.
func TestRenameRetriesABusyFile(t *testing.T) {
	inUse := errors.New("in use")
	busy := func(err error) bool { return errors.Is(err, inUse) }
	tries := 0
	fails := func(n int, with error) func(string, string) error {
		tries = 0
		return func(string, string) error {
			if tries++; tries <= n {
				return with
			}
			return nil
		}
	}

	if err := retryRename(fails(3, inUse), busy, "a", "b"); err != nil || tries != 4 {
		t.Errorf("busy 3 times: %v after %d tries, want success on the 4th", err, tries)
	}

	start := time.Now()
	err := retryRename(fails(1<<30, inUse), busy, "a", "b")
	if took := time.Since(start); !errors.Is(err, inUse) || tries < 2 || took < renameRetryFor || took > renameRetryFor+time.Second {
		t.Errorf("always busy: %v after %d tries and %v, want the last error after %v", err, tries, took, renameRetryFor)
	}

	other := errors.New("no such file")
	if err := retryRename(fails(3, other), busy, "a", "b"); err != other || tries != 1 {
		t.Errorf("another error: %v after %d tries, want it at once", err, tries)
	}
}

// B23a: a damaged offline.json is reported and stays as it is.
func TestB23DamagedOfflineFileIsReportedAndKept(t *testing.T) {
	offlineHome(t)
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("maths", "#fff"); err != nil {
		t.Fatal(err)
	}
	path, _ := offlinePath()
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, half := range [][]byte{whole[:len(whole)/2], {}} {
		if err := os.WriteFile(path, half, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = NewOfflineClient()
		var damaged *DamagedFileError
		if !errors.As(err, &damaged) || damaged.Path != path {
			t.Errorf("%d bytes: NewOfflineClient error %v, want damaged %s", len(half), err, path)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, half) {
			t.Errorf("%d bytes: the damaged file was changed to %q", len(half), got)
		}
	}
}

// B23b: a damaged pending file is set aside, and new sessions are kept.
func TestB23DamagedPendingFileIsSetAside(t *testing.T) {
	offlineHome(t)
	c := windowClient(deadURL)
	path, err := outboxPath(c.userID)
	if err != nil {
		t.Fatal(err)
	}
	var damaged [][]byte
	for n := 0; n < 2; n++ { // twice within a second: both are kept
		if err := writeOutbox(c.userID, []map[string]interface{}{pendingRow(1, n), pendingRow(2, n)}); err != nil {
			t.Fatal(err)
		}
		whole, _ := os.ReadFile(path)
		damaged = append(damaged, whole[:len(whole)/2])
		if err := os.WriteFile(path, damaged[n], 0600); err != nil {
			t.Fatal(err)
		}
		if err := c.insertSession(pendingRow(3, n)); !errors.Is(err, ErrQueued) {
			t.Fatalf("saving after the damage: %v, want the session kept", err)
		}
		if got := c.PendingSessions(); got != 1 {
			t.Errorf("queued %d, want the new session only", got)
		}
	}
	kept, _ := filepath.Glob(strings.TrimSuffix(path, ".json") + ".damaged-*.json")
	if len(kept) != 2 {
		t.Fatalf("damaged files kept: %v, want 2", kept)
	}
	for _, want := range damaged {
		found := false
		for _, name := range kept {
			got, _ := os.ReadFile(name)
			found = found || bytes.Equal(got, want)
		}
		if !found {
			t.Errorf("a damaged file's content is gone: %q", want)
		}
	}
}
