package welcome

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type fakeClient struct {
	offline bool
	profile api.Profile
	habits  []common.Habit
	saved   map[string]interface{}
	added   []string
	colours []string
	addErr  func(try int) error // of a try to add a subject, from 1
	stored  bool                // a failed try stored the subject after all
	tries   int
	saveErr error // of a save that marks setup done
}

func (f *fakeClient) Offline() bool                    { return f.offline }
func (f *fakeClient) Email() string                    { return "" }
func (f *fakeClient) GetProfile() (api.Profile, error) { return f.profile, nil }
func (f *fakeClient) ListHabits() ([]common.Habit, error) {
	return f.habits, nil
}
func (f *fakeClient) SaveProfile(m map[string]interface{}) error {
	f.saved = m
	if m["setup_done"] == true {
		return f.saveErr
	}
	return nil
}
func (f *fakeClient) AddHabit(name, colour string) (int, error) {
	f.tries++
	var err error
	if f.addErr != nil {
		err = f.addErr(f.tries)
	}
	if err == nil || f.stored {
		f.added = append(f.added, name)
		f.colours = append(f.colours, colour)
		f.habits = append(f.habits, common.Habit{ID: len(f.added), Name: name, Color: colour})
	}
	return len(f.added), err
}

type world struct {
	account *fakeClient
	local   *fakeClient
	logins  int
}

func newWorld() *world {
	return &world{account: &fakeClient{profile: api.Profile{DailyGoalMinutes: 240}}, local: &fakeClient{offline: true}}
}

func (w *world) deps() Deps {
	auth := func(email, pw string) (api.AuthToken, error) {
		w.logins++
		if pw != "rightpass" {
			return api.AuthToken{}, errors.New("login failed: Invalid login credentials")
		}
		return api.AuthToken{AccessToken: "t", Email: email}, nil
	}
	return Deps{
		Login:    auth,
		Register: auth,
		SignedIn: func(api.AuthToken) (Client, string, error) { return w.account, "", nil },
		Offline:  func() (Client, error) { return w.local, nil },
	}
}

// run applies msg and every message its commands produce (not the cursor
// blink, which waits).
func run(m Model, msg tea.Msg) Model {
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		next, cmd := m.Update(queue[0])
		m = next.(Model)
		queue = append(queue[1:], drain(cmd)...)
	}
	return m
}

func drain(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case got := <-done:
		switch msg := got.(type) {
		case tea.BatchMsg:
			var out []tea.Msg
			for _, c := range msg {
				out = append(out, drain(c)...)
			}
			return out
		case tea.QuitMsg, nil:
			return nil
		default:
			return []tea.Msg{msg}
		}
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

func keys(m Model, ks ...string) Model {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m = run(m, msg)
	}
	return m
}

func typeText(m Model, s string) Model {
	return run(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func TestWrongPasswordSaysSoAndKeepsTheEmail(t *testing.T) {
	w := newWorld()
	m := keys(New(w.deps(), false), "s")
	m = typeText(m, "alex@tpom.test")
	m = keys(m, "enter")
	m = typeText(m, "nope")
	m = keys(m, "enter")
	v := m.View()
	if !strings.Contains(v, "Wrong email or password") || m.outcome != Quit || m.screen != credsScreen {
		t.Fatalf("wrong password: screen %d\n%s", m.screen, v)
	}
	if m.fields[0].Value() != "alex@tpom.test" || m.fields[1].Value() != "" || m.focus != 1 {
		t.Errorf("want the email kept and the password cleared and focused: %q %q focus %d",
			m.fields[0].Value(), m.fields[1].Value(), m.focus)
	}
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	if m.screen != setupScreen || !strings.Contains(m.View(), "Signed in as alex@tpom.test") {
		t.Fatalf("after the right password: screen %d\n%s", m.screen, m.View())
	}
}

func TestRegisterChecksBeforeAsking(t *testing.T) {
	w := newWorld()
	m := keys(New(w.deps(), false), "c")
	m = typeText(m, "not-an-email")
	m = keys(m, "enter")
	if !strings.Contains(m.View(), "email address") || m.focus != 0 {
		t.Fatalf("bad email not caught at once:\n%s", m.View())
	}
	m.fields[0].SetValue("new@tpom.test")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "tab")
	m = typeText(m, "rightpasz")
	m = keys(m, "enter")
	if !strings.Contains(m.View(), "do not match") || w.logins != 0 {
		t.Fatalf("mismatch not caught:\n%s", m.View())
	}
}

func TestNewAccountAnswersTheSetupQuestions(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	w := newWorld()
	m := keys(New(w.deps(), false), "c")
	m = typeText(m, "new@tpom.test")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	if !strings.Contains(m.View(), "Account created for new@tpom.test") {
		t.Fatalf("no greeting:\n%s", m.View())
	}
	m = keys(m, "enter") // empty name: refused
	if !strings.Contains(m.View(), "1 to 24 characters") {
		t.Fatalf("empty name accepted:\n%s", m.View())
	}
	m = typeText(m, "Nina")
	m = keys(m, "enter")
	m = typeText(m, "maths, chemistry")
	m = keys(m, "enter")
	m = keys(m, "ctrl+u")
	m = typeText(m, "2,5")
	m = keys(m, "enter", "enter") // goal; keep yes
	if m.outcome != Ready {
		t.Fatalf("not done:\n%s", m.View())
	}
	f := w.account
	if f.saved["display_name"] != "Nina" || f.saved["daily_goal_minutes"] != 150 || f.saved["timezone"] != "Asia/Tokyo" || f.saved["listed"] != true || f.saved["setup_done"] != true {
		t.Errorf("saved %v", f.saved)
	}
	if strings.Join(f.added, ",") != "maths,chemistry" {
		t.Errorf("subjects %v", f.added)
	}
}

func TestSetUpAccountGoesStraightIn(t *testing.T) {
	w := newWorld()
	w.account.profile.SetupDone = true
	m := keys(New(w.deps(), false), "enter")
	m = typeText(m, "alex@tpom.test")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	if m.outcome != Ready || m.Client() != w.account {
		t.Fatalf("outcome %d", m.outcome)
	}
}

func TestOfflineAsksOnlySubjectsAndGoal(t *testing.T) {
	w := newWorld()
	m := keys(New(w.deps(), false), "o")
	if !strings.Contains(m.View(), "1 of 2") {
		t.Fatalf("offline setup:\n%s", m.View())
	}
	m = keys(m, "esc")
	if m.screen != chooseScreen {
		t.Fatalf("esc should go back to the choice")
	}
	m = keys(m, "o")
	m = typeText(m, "history")
	m = keys(m, "enter", "enter")
	if m.outcome != Ready || m.Client() != w.local {
		t.Fatalf("outcome %d", m.outcome)
	}
	if _, ok := w.local.saved["display_name"]; ok || w.local.saved["setup_done"] != true || len(w.local.added) != 1 {
		t.Errorf("offline saved %v added %v", w.local.saved, w.local.added)
	}
}

func TestEscOnTheFirstScreenDoesNotQuit(t *testing.T) {
	m := keys(New(newWorld().deps(), false), "esc")
	if m.outcome != Quit || m.screen != chooseScreen {
		t.Fatalf("screen %d", m.screen)
	}
	m = keys(m, "c", "esc")
	if m.screen != chooseScreen {
		t.Fatalf("esc from the form should go back, screen %d", m.screen)
	}
}

func TestDefaultsAreKeptWithEnterAndReplacedByTyping(t *testing.T) {
	w := newWorld()
	w.account.habits = nil
	m := keys(New(w.deps(), false), "o")
	m = typeText(m, "art")
	m = keys(m, "enter")
	if m.input.Value() != "" || !strings.Contains(m.View(), "keeps 4.") {
		t.Fatalf("goal should start empty with 4 as default:\n%s", m.View())
	}
	m = typeText(m, "3")
	m = keys(m, "enter")
	if w.local.saved["daily_goal_minutes"] != 180 {
		t.Errorf("goal saved %v, want 180", w.local.saved["daily_goal_minutes"])
	}
}

func TestEnterCreatesAnAccountOnlyWhereThereNeverWasOne(t *testing.T) {
	for _, never := range []bool{true, false} {
		want := signIn
		if never {
			want = register
		}
		for _, fromOffline := range []bool{false, true} {
			d := newWorld().deps()
			d.NeverHadAccount = never
			if m := keys(New(d, fromOffline), "enter"); m.screen != credsScreen || m.mode != want {
				t.Errorf("never %v, from offline %v:\n%s", never, fromOffline, m.View())
			}
		}
	}
}

func TestFromOfflineCanGoBack(t *testing.T) {
	w := newWorld()
	m := New(w.deps(), true)
	if !strings.Contains(m.View(), "Keep using offline") {
		t.Fatalf("no way back:\n%s", m.View())
	}
	m = keys(m, "q")
	if m.outcome != KeepOffline {
		t.Errorf("outcome %d", m.outcome)
	}
}

func TestFriendlyAuthErrors(t *testing.T) {
	for in, want := range map[string]string{
		"signup failed: User already registered":                   "already an account",
		"login failed: Email not confirmed":                        "Confirm your email",
		"login request failed: dial tcp 1.2.3.4:443: no route":     "Could not reach",
		"signup failed: Password should be at least 6 characters.": "at least 6",
		"something odd": "Could not sign in: something odd",
	} {
		if got := friendlyAuthError(errors.New(in), false); !strings.Contains(got, want) {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// toSubjects registers a new account and answers the name, up to the
// question about subjects.
func toSubjects(w *world) Model {
	m := keys(New(w.deps(), false), "c")
	m = typeText(m, "new@tpom.test")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	m = typeText(m, "rightpass")
	m = keys(m, "enter")
	m = typeText(m, "Nina")
	return keys(m, "enter")
}

// Subjects answered in two goes (back and forth in the questions) still get
// twelve colours.
func TestB10WelcomeGivesTwelveSubjectsTwelveColours(t *testing.T) {
	w := newWorld()
	m := toSubjects(w)
	m = typeText(m, "s1,s2,s3,s4")
	m = keys(m, "enter", "esc", "ctrl+u")
	m = typeText(m, "s1,s2,s3,s4,s5,s6,s7,s8")
	m = keys(m, "enter", "esc", "ctrl+u")
	m = typeText(m, "s1,s2,s3,s4,s5,s6,s7,s8,s9,s10,s11,s12")
	m = keys(m, "enter", "enter", "enter")
	if m.outcome != Ready {
		t.Fatalf("not done:\n%s", m.View())
	}
	f := w.account
	seen := map[string]bool{}
	for _, c := range f.colours {
		seen[c] = true
	}
	if len(f.colours) != 12 || len(seen) != 12 {
		t.Errorf("%d subjects in %d colours: %v %v", len(f.colours), len(seen), f.added, f.colours)
	}
	firstSix := "#ff9e64 #bb9af7 #9ece6a #e0af68 #7dcfff #f7768e"
	if got := strings.Join(f.colours[:min(6, len(f.colours))], " "); got != firstSix {
		t.Errorf("first six = %s", got)
	}
}

func TestB11WelcomeKeepsAskingAboutALongName(t *testing.T) {
	for name, long := range map[string]string{
		"letters": "abcdefghij" + "klmnopqrst" + strings.Repeat("u", 21),
		"emoji":   strings.Repeat("\U0001F393", 41),
	} {
		r := []rune(long)
		want := "\"" + string(r[:20]) + "\u2026\" is too long: use at most 40 characters."
		forty := string(r[:40])
		for _, mode := range []string{"signed in", "offline"} {
			for _, typed := range []string{"maths, " + long, long} {
				t.Run(name+" "+mode, func(t *testing.T) {
					w := newWorld()
					f, m := w.account, Model{}
					if mode == "offline" {
						f, m = w.local, keys(New(w.deps(), false), "o")
					} else {
						m = toSubjects(w)
					}
					question := m.q
					m = typeText(m, typed)
					m = keys(m, "enter")
					if m.q != question || m.outcome == Ready {
						t.Fatalf("left the question:\n%s", m.View())
					}
					if m.err != want || !strings.Contains(m.View(), "is too long") {
						t.Errorf("message %q, want %q\n%s", m.err, want, m.View())
					}
					if len(f.added) != 0 || f.saved["setup_done"] != nil {
						t.Errorf("saved added=%v profile=%v", f.added, f.saved)
					}
					if m.input.Value() != typed {
						t.Errorf("the typed text is gone: %q", m.input.Value())
					}

					m = keys(m, "ctrl+u")
					m = typeText(m, "maths, "+forty)
					m = keys(m, "enter", "enter") // subjects, goal
					if mode == "signed in" {
						m = keys(m, "enter") // public board
					}
					if m.outcome != Ready {
						t.Fatalf("40 characters refused:\n%s", m.View())
					}
					if got := strings.Join(f.added, "|"); got != "maths|"+forty {
						t.Errorf("added %q", got)
					}
				})
			}
		}
	}
}

// Subjects that could not be saved when they were answered are said to be
// missing and are there at the end, each once; setup is not done before that.
func TestSubjectsAreNotLostWhenSavingFails(t *testing.T) {
	down := errors.New("server error 503")
	for name, test := range map[string]struct {
		fails  func(try int) bool
		stored bool // the server stored it, only the reply was lost
		ends   int  // how often the last question is answered until it works
	}{
		"the first":                {func(try int) bool { return try == 1 }, false, 1},
		"the second":               {func(try int) bool { return try == 2 }, false, 1},
		"a lost reply":             {func(try int) bool { return try == 1 }, true, 1},
		"still down at the end":    {func(try int) bool { return try <= 2 }, false, 2},
		"halfway down at the end":  {func(try int) bool { return try == 1 || try == 3 }, false, 2},
		"lost replies all the way": {func(try int) bool { return true }, true, 2},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			f := w.account
			f.stored = test.stored
			f.addErr = func(try int) error {
				if test.fails(try) {
					return down
				}
				return nil
			}
			m := toSubjects(w)
			m = typeText(m, "maths, biology")
			m = keys(m, "enter")
			if !strings.Contains(m.View(), "not saved yet") {
				t.Errorf("nothing said about the subjects:\n%s", m.View())
			}
			m = keys(m, "enter") // goal
			for range test.ends - 1 {
				m = keys(m, "enter")
				if m.outcome == Ready || f.saved["setup_done"] != nil || !strings.Contains(m.View(), down.Error()) {
					t.Fatalf("setup went on without the subjects, saved %v:\n%s", f.saved, m.View())
				}
			}
			m = keys(m, "enter")
			if m.outcome != Ready || f.saved["setup_done"] != true {
				t.Fatalf("not done, saved %v:\n%s", f.saved, m.View())
			}
			if got := strings.Join(f.added, ","); got != "maths,biology" || f.colours[0] == f.colours[1] {
				t.Errorf("subjects %s in colours %v", got, f.colours)
			}
		})
	}
}

const boardQuestion = "Show me on the public board?"

// toBoardQuestion registers a new account and keeps every answer up to the
// question about the public board.
func toBoardQuestion(w *world) Model {
	m := toSubjects(w)
	m = typeText(m, "maths")
	return keys(m, "enter", "enter") // subjects, goal
}

// The first question of a sign-up says that the account is there already, with
// the keys in view. Later questions, Settings and offline do not.
func TestSignUpSaysTheAccountIsMade(t *testing.T) {
	for _, size := range boardSizes {
		w := newWorld()
		m := keys(typeText(keys(run(New(w.deps(), false), size), "c"), "new@tpom.test"), "enter")
		m = keys(typeText(keys(typeText(m, "rightpass"), "enter"), "rightpass"), "enter")
		if view := flat(m); !strings.Contains(view, setup.AccountMade) || !strings.Contains(view, "Your name") || !strings.Contains(view, "ctrl+c quit") {
			t.Fatalf("%v: first question:\n%s", size, m.View())
		}
		m = keys(typeText(m, "Nina"), "enter")
		if strings.Contains(flat(m), setup.AccountMade) {
			t.Errorf("%v: said again:\n%s", size, m.View())
		}
	}
	name := "Max"
	w := newWorld()
	w.account.profile = api.Profile{DisplayName: &name, DailyGoalMinutes: 240, SetupDone: true}
	edit := NewEdit(w.deps(), w.account)
	for where, m := range map[string]Model{"Settings": run(edit, edit.Init()()), "offline": keys(New(w.deps(), false), "o")} {
		if strings.Contains(flat(m), setup.AccountMade) {
			t.Errorf("%s:\n%s", where, m.View())
		}
	}
}

// Leaving a sign-up, on the first question or a later one, keeps the account:
// signing in comes back to the questions, and nothing puts the person on the
// public board before the last one is answered.
func TestLeavingSignUpAndSigningInAgain(t *testing.T) {
	for _, answered := range [][]string{nil, {"Nina", "maths"}} {
		w := newWorld()
		m := keys(typeText(keys(New(w.deps(), false), "c"), "new@tpom.test"), "enter")
		m = keys(typeText(keys(typeText(m, "rightpass"), "enter"), "rightpass"), "enter")
		notListed := func() {
			t.Helper()
			if w.account.saved["listed"] != nil || w.account.saved["setup_done"] != nil {
				t.Fatalf("after %v: saved %v", answered, w.account.saved)
			}
		}
		for _, a := range answered {
			m = keys(typeText(m, a), "enter")
			notListed()
			if a == "Nina" {
				w.account.profile.DisplayName = &a // what the server has now
			}
		}
		if m = keys(m, "ctrl+c"); m.outcome != Quit {
			t.Fatalf("outcome %d", m.outcome)
		}
		notListed()

		m = keys(typeText(keys(New(w.deps(), false), "s"), "new@tpom.test"), "enter")
		m = keys(typeText(m, "rightpass"), "enter")
		// Subjects added before leaving are not asked again.
		questions := "1 of 4"
		if answered != nil {
			questions = "1 of 3"
		}
		if m.outcome == Ready || !strings.Contains(m.View(), questions) {
			t.Fatalf("after %v, signing in again:\n%s", answered, m.View())
		}
		if answered == nil {
			m = keys(typeText(m, "Nina"), "enter")
			m = typeText(m, "maths")
		}
		m = keys(m, "enter", "enter") // name and goal, or subjects and goal
		notListed()
		m = keys(m, "enter")
		if m.outcome != Ready || w.account.saved["listed"] != true || w.account.saved["setup_done"] != true {
			t.Errorf("after %v, finished: outcome %d saved %v", answered, m.outcome, w.account.saved)
		}
	}
}

// flat is the screen as running text, without the box around it.
func flat(m Model) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(m.View(), "│", " ")), " ")
}

// The sizes the screens are checked at.
var boardSizes = []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 60, Height: 20}}

func TestTheLastQuestionIsThePublicBoardAndEnterMeansYes(t *testing.T) {
	for _, size := range boardSizes {
		for typed, want := range map[string]bool{"": true, "y": true, "yes": true, "n": false, "no": false} {
			w := newWorld()
			m := run(toBoardQuestion(w), size)
			view := flat(m)
			if m.outcome == Ready || !strings.Contains(view, boardQuestion) || !strings.Contains(view, "4 of 4") || !strings.Contains(view, "Enter keeps yes.") {
				t.Fatalf("%v: no question about the board:\n%s", size, m.View())
			}
			if typed != "" {
				m = typeText(m, typed)
			}
			m = keys(m, "enter")
			if m.outcome != Ready || w.account.saved["listed"] != want || w.account.saved["setup_done"] != true {
				t.Errorf("%v %q: saved %v, want listed %v", size, typed, w.account.saved, want)
			}
		}
	}
}

func TestTheBoardQuestionTakesOnlyYesOrNo(t *testing.T) {
	w := newWorld()
	m := typeText(toBoardQuestion(w), "maybe")
	m = keys(m, "enter")
	if m.outcome == Ready || !strings.Contains(m.View(), "Type y or n.") || w.account.saved["setup_done"] != nil {
		t.Fatalf("maybe was taken:\n%s", m.View())
	}
	m = keys(m, "ctrl+u")
	m = typeText(m, "y")
	m = keys(m, "enter")
	if m.outcome != Ready || w.account.saved["listed"] != true {
		t.Errorf("saved %v", w.account.saved)
	}
}

// Settings (p) on a set up account: the default is what it has now, and enter
// leaves it alone.
func TestEditKeepsTheBoardChoice(t *testing.T) {
	name := "Max"
	for _, size := range boardSizes {
		for _, listed := range []bool{true, false} {
			for typed, want := range map[string]interface{}{"": nil, "y": true, "n": false} {
				w := newWorld()
				w.account.profile = api.Profile{DisplayName: &name, Timezone: "UTC", DailyGoalMinutes: 240, SetupDone: true, Listed: listed}
				m := NewEdit(w.deps(), w.account)
				m = run(run(m, size), m.Init()())
				m = keys(m, "enter", "enter", "enter") // name, goal, time zone
				def := "keeps no."
				if listed {
					def = "keeps yes."
				}
				if view := flat(m); !strings.Contains(view, boardQuestion) || !strings.Contains(view, def) {
					t.Fatalf("%v listed %v: want %q:\n%s", size, listed, def, m.View())
				}
				if typed != "" {
					m = typeText(m, typed)
				}
				m = keys(m, "enter")
				if got := w.account.saved["listed"]; m.outcome != Ready || got != want {
					t.Errorf("%v listed %v, %q: wrote %v, want %v", size, listed, typed, got, want)
				}
			}
		}
	}
}

// A save without a good answer may have stored the choice about the board: the
// screen says so, offers no default, and takes no empty answer.
func TestBoardQuestionAfterAFailedSave(t *testing.T) {
	name := "Max"
	w := newWorld()
	w.account.profile = api.Profile{DisplayName: &name, Timezone: "UTC", DailyGoalMinutes: 240, SetupDone: true}
	// No answer: the choice may be stored all the same.
	w.account.saveErr = &url.Error{Op: "Patch", URL: "https://abcdefghijklmnopqrst.supabase.co/rest/v1/user_settings?user_id=eq.00000000-0000-0000-0000-000000000000", Err: context.DeadlineExceeded}
	m := NewEdit(w.deps(), w.account)
	m = run(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	m = run(m, m.Init()())
	m = typeText(keys(m, "enter", "enter", "enter"), "y") // name, goal, time zone
	m = keys(m, "enter")
	view := flat(m)
	if m.outcome == Ready || strings.Contains(view, "keeps no") || !strings.Contains(view, "does not know whether this changed who sees you") ||
		!strings.Contains(view, "ctrl+c quit") {
		t.Fatalf("after a lost reply:\n%s", m.View())
	}
	w.account.saveErr, w.account.saved = nil, nil
	m = keys(m, "ctrl+u", "enter")
	if m.outcome == Ready || w.account.saved != nil || !strings.Contains(m.View(), "Type y or n.") {
		t.Fatalf("empty answer: saved %v:\n%s", w.account.saved, m.View())
	}
	m = keys(typeText(m, "n"), "enter")
	if m.outcome != Ready || w.account.saved["listed"] != false {
		t.Errorf("saved %v", w.account.saved)
	}
}

// Every screen says who really sees what, and signing up shows where the
// privacy page is.
func TestTextsAboutWhoSeesYou(t *testing.T) {
	w := newWorld()
	first := New(w.deps(), false)
	for screen, c := range map[string]struct {
		m    Model
		want []string
	}{
		"first":        {first, []string{"There is a public board you can join.", "You choose whether others can see them."}},
		"from offline": {New(w.deps(), true), []string{"to join the public board if you like.", "moves to your account."}},
		"create":       {keys(first, "c"), []string{"Privacy: https://tpom.maxbakker.com/privacy"}},
		"name":         {keys(typeText(keys(typeText(keys(typeText(keys(first, "c"), "new@tpom.test"), "enter"), "rightpass"), "enter"), "rightpass"), "enter"), []string{"Shown on the public board if you join it. 1 to 24 characters."}},
		"subjects":     {toSubjects(newWorld()), []string{"If you join the public board, others see your hours per subject."}},
		"question":     {toBoardQuestion(newWorld()), []string{"Anyone on the internet, also without an account, can then see your name, hours, subjects and latest sessions.", "You can change this in Settings."}},
	} {
		view := flat(c.m)
		for _, s := range c.want {
			if !strings.Contains(view, s) {
				t.Errorf("%s: lacks %q:\n%s", screen, s, c.m.View())
			}
		}
		if strings.Contains(view, "with an account sees") || strings.Contains(view, "ranks everyone") || strings.Contains(view, "with everyone else") {
			t.Errorf("%s: old text:\n%s", screen, c.m.View())
		}
	}
}

// Somebody locked out is told what to do, after a wrong password only.
func TestWrongPasswordSaysWhatToDoWhenForgotten(t *testing.T) {
	w := newWorld()
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 60, Height: 20}} {
		m := keys(run(New(w.deps(), false), size), "s")
		m = typeText(m, "alex@tpom.test")
		m = keys(m, "enter")
		m = typeText(m, "nope")
		m = keys(m, "enter")
		text := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.View()), "│", "")), " ")
		for _, want := range []string{"Wrong email or password.", common.ForgotPasswordKey, "ctrl+f forgot password", "esc back"} {
			if !strings.Contains(text, strings.Join(strings.Fields(want), " ")) {
				t.Errorf("%dx%d: no %q in:\n%s", size.Width, size.Height, want, m.View())
			}
		}
	}
	if got := friendlyAuthError(errors.New("signup request failed: dial tcp"), true); strings.Contains(got, "Forgot") {
		t.Errorf("registering: %q", got)
	}
}

// A long message on the first screen leaves every choice and the keys in view.
func TestALongGreetingKeepsTheChoices(t *testing.T) {
	m := New(newWorld().deps(), false)
	m.SetNotice("Your account is deleted.\nKept on this computer:\n  ~/tpom-export-* (2)\n" +
		"  ~/.pomo/offline-uploaded-20261001-120000.json\n  ~/.pomo/pomo.db\n  ~/.pomo/offline-not-moved-2026-12-29.json")
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 60, Height: 20}} {
		view := ansi.Strip(run(m, size).View())
		for _, want := range []string{"Your account is deleted.", "offline-not-moved-2026-12-29.json", "Sign in", "Create an account", "Use offline", "q quit"} {
			if !strings.Contains(view, want) {
				t.Errorf("%dx%d: no %q:\n%s", size.Width, size.Height, want, view)
			}
		}
	}
}
