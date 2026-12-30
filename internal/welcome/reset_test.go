package welcome

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// refusal is a reply of the sign-in server.
func refusal(status int, code, msg string) error {
	return &api.APIError{Status: status, Body: fmt.Sprintf(`{"error_code":%q,"msg":%q}`, code, msg)}
}

var errDial = &url.Error{Op: "Post", URL: "http://x", Err: &net.OpError{Op: "dial", Err: errors.New("refused")}}

// forgetful is the server and the clock of the screens of a forgotten
// password: each step answers the next of its errors.
type forgetful struct {
	*world
	clock                      time.Time
	sendErr, checkErr, setErr  []error
	sent, checked, set, unsure []string
	signedIn                   []api.AuthToken
	signInErr                  error
}

func next(errs *[]error) error {
	if len(*errs) == 0 {
		return nil
	}
	err := (*errs)[0]
	*errs = (*errs)[1:]
	return err
}

func (f *forgetful) model(size tea.WindowSizeMsg) Model {
	d := f.deps()
	d.SendCode = func(email string) error {
		f.sent = append(f.sent, email)
		return next(&f.sendErr)
	}
	d.CheckCode = func(email, code string) (api.AuthToken, error) {
		f.checked = append(f.checked, email+" "+code)
		if err := next(&f.checkErr); err != nil {
			return api.AuthToken{}, err
		}
		return api.AuthToken{AccessToken: "from-code", Email: email}, nil
	}
	d.SetPassword = func(t api.AuthToken, pw, unsure string) error {
		if t.AccessToken != "from-code" {
			return errors.New("no sign-in")
		}
		f.set, f.unsure = append(f.set, pw), append(f.unsure, unsure)
		return next(&f.setErr)
	}
	d.SignedIn = func(t api.AuthToken) (Client, string, error) {
		f.signedIn = append(f.signedIn, t)
		return f.account, "Your offline session (1.0h) is now in your account.", f.signInErr
	}
	m := New(d, false)
	m.now = func() time.Time { return f.clock }
	return run(m, size)
}

func newForgetful() *forgetful {
	return &forgetful{world: newWorld(), clock: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}
}

// says fails unless the screen has every text and fits its window.
func says(t *testing.T, m Model, want ...string) {
	t.Helper()
	view := flat(m)
	for _, w := range want {
		if !strings.Contains(view, strings.Join(strings.Fields(w), " ")) {
			t.Errorf("%dx%d: no %q:\n%s", m.width, m.height, w, m.View())
		}
	}
	// The last key of the screen is in view.
	if !strings.Contains(view, "quit") && !strings.Contains(view, "esc back") {
		t.Errorf("%dx%d: the keys are cut off:\n%s", m.width, m.height, m.View())
	}
}

// toCode asks for a code for alex.
func toCode(m Model) Model {
	m = typeText(keys(m, "s"), "alex@tpom.test")
	return keys(m, "ctrl+f", "enter")
}

// toNewPassword types a code too.
func toNewPassword(m Model) Model { return keys(typeText(toCode(m), "123 456"), "enter") }

// choosePassword types both fields and enters them.
func choosePassword(m Model, pw, again string) Model {
	m = keys(typeText(m, pw), "tab")
	return keys(typeText(m, again), "enter")
}

func TestForgottenPassword(t *testing.T) {
	for _, size := range boardSizes {
		f := newForgetful()
		m := toCode(f.model(size))
		says(t, m, "If there is an account for alex@tpom.test, a code is on its way. It works for 15 minutes.",
			"ctrl+r send again", "esc back")
		m = keys(typeText(m, " 123 456 "), "enter")
		says(t, m, "Choose a new password of at least 6 characters.", "New password", "Again")
		if !slices.Equal(f.checked, []string{"alex@tpom.test 123456"}) || len(f.signedIn) != 0 {
			t.Fatalf("checked %q, signed in %d times before a password", f.checked, len(f.signedIn))
		}
		m = choosePassword(m, "brandnew1", "brandnew1")
		if len(f.signedIn) != 1 || f.signedIn[0].AccessToken != "from-code" || !slices.Equal(f.set, []string{"brandnew1"}) {
			t.Fatalf("set %q, signed in %+v", f.set, f.signedIn)
		}
		// Unfinished setup is asked for, as after any sign-in.
		if m.screen != setupScreen {
			t.Fatalf("screen %d:\n%s", m.screen, m.View())
		}
		says(t, m, "Signed in as alex@tpom.test.", common.NewPasswordSet, "offline session")
		if m.reset.token.AccessToken != "" || m.reset.unsure != "" {
			t.Errorf("the sign-in of the code is still held: %+v", m.reset)
		}
	}
}

func TestForgottenPasswordOfASetUpAccount(t *testing.T) {
	f := newForgetful()
	f.account.profile.SetupDone = true
	m := choosePassword(toNewPassword(f.model(boardSizes[0])), "brandnew1", "brandnew1")
	if m.outcome != Ready || !strings.Contains(m.Notice(), common.NewPasswordSet) {
		t.Errorf("outcome %d, notice %q", m.outcome, m.Notice())
	}
}

func TestNoCodeIsPromisedWhenSendingFails(t *testing.T) {
	for _, size := range boardSizes {
		for _, c := range []struct {
			err  error
			want string
		}{
			{refusal(400, "email_address_not_authorized", "Email address cannot be used"), common.NoMail},
			{refusal(500, "unexpected_failure", "Error sending recovery email"), common.NoMail},
			{refusal(429, "over_email_send_rate_limit", "email rate limit exceeded"), "Too many tries. Wait a minute and try again."},
			{refusal(400, "validation_failed", "Unable to validate email address"), "That email address does not look right."},
			{refusal(504, "", ""), "No answer from the server. Try again."},
			{errDial, "No connection. No code was sent."},
		} {
			f := newForgetful()
			f.sendErr = []error{c.err}
			m := toCode(f.model(size))
			says(t, m, c.want, "enter send the code", "esc back")
			if strings.Contains(flat(m), "on its way") {
				t.Errorf("promised a code:\n%s", m.View())
			}
			// The way on: enter tries again at once.
			m = keys(m, "enter")
			says(t, m, "a code is on its way")
		}
	}
}

func TestWrongCodes(t *testing.T) {
	for _, size := range boardSizes {
		f := newForgetful()
		f.checkErr = []error{
			refusal(403, "otp_expired", "Token has expired or is invalid"),
			refusal(429, "over_request_rate_limit", "Request rate limit reached"),
			errDial,
		}
		m := toCode(f.model(size))
		for _, typed := range []string{"", "12345", "abcdef"} {
			m = keys(typeText(keys(m, "ctrl+u"), typed), "enter")
			says(t, m, "Type the code from the mail: digits only.")
		}
		if len(f.checked) != 0 {
			t.Fatalf("asked the server: %q", f.checked)
		}
		m = keys(m, "ctrl+u")
		for _, want := range []string{
			"That code is wrong, has expired or was already used.",
			"Too many tries. Wait a minute and try again.",
			"No connection. Try again.",
		} {
			m = keys(typeText(m, "000000"), "enter")
			says(t, m, want, "ctrl+r send again", "esc back")
			if m.screen != resetCodeScreen || m.fields[0].Value() != "" {
				t.Fatalf("screen %d, field %q", m.screen, m.fields[0].Value())
			}
		}
	}
}

func TestANewCodeAfterAMinute(t *testing.T) {
	f := newForgetful()
	m := toCode(f.model(boardSizes[0]))
	f.clock = f.clock.Add(20 * time.Second)
	m = keys(m, "ctrl+r")
	says(t, m, "A new code can be sent in 40 seconds.")
	// Nor by way of the address: the code that was sent can still be typed.
	m = keys(m, "esc", "enter")
	says(t, m, "A new code can be sent in 40 seconds.", "Code")
	if len(f.sent) != 1 || m.screen != resetCodeScreen {
		t.Fatalf("sent %d, screen %d", len(f.sent), m.screen)
	}
	f.clock = f.clock.Add(40 * time.Second)
	m = keys(m, "ctrl+r")
	says(t, m, "If there is an account for alex@tpom.test, a new code is on its way.", "Only the newest code works.")
	if len(f.sent) != 2 {
		t.Errorf("sent %d", len(f.sent))
	}
	// Another address need not wait.
	m = keys(m, "esc", "ctrl+u")
	m = keys(typeText(m, "other@tpom.test"), "enter")
	if len(f.sent) != 3 || f.sent[2] != "other@tpom.test" {
		t.Errorf("sent %q", f.sent)
	}
}

func TestNewPasswordRefused(t *testing.T) {
	for _, size := range boardSizes {
		f := newForgetful()
		f.setErr = []error{
			refusal(422, "same_password", "New password should be different"),
			refusal(422, "weak_password", "Password should be at least 8 characters."),
			refusal(403, "bad_jwt", "invalid JWT: token is expired"),
			errDial,
			&url.Error{Op: "Put", URL: "http://x", Err: timeout{}},
		}
		m := toNewPassword(f.model(size))
		m = choosePassword(m, "five5", "five5")
		says(t, m, "Use a password of at least 6 characters.")
		m = keys(m, "ctrl+u", "tab", "ctrl+u", "tab")
		m = choosePassword(m, "brandnew1", "brandnew2")
		says(t, m, "The passwords do not match. Type it again.")
		if len(f.set) != 0 {
			t.Fatalf("asked the server: %q", f.set)
		}
		m = keys(m, "ctrl+u", "tab", "ctrl+u")
		for _, want := range []string{
			"That is already your password. Choose a different one.",
			"Password should be at least 8 characters.",
			"This took too long. Ask for a new code.",
			"Not changed: no connection.",
			api.PasswordUnsure,
		} {
			m = choosePassword(m, "brandnew1", "brandnew1")
			says(t, m, want, "esc back")
			if m.screen != resetPasswordScreen || m.focus != 0 || m.fields[0].Value() != "" || m.fields[1].Value() != "" || len(f.signedIn) != 0 {
				t.Fatalf("%q: screen %d focus %d signed in %d", want, m.screen, m.focus, len(f.signedIn))
			}
		}
		// The next try says which password may be saved already.
		m = choosePassword(m, "brandnew1", "brandnew1")
		if f.unsure[len(f.unsure)-1] != "brandnew1" || f.unsure[0] != "" || len(f.signedIn) != 1 {
			t.Errorf("unsure %q, signed in %d", f.unsure, len(f.signedIn))
		}
	}
}

type timeout struct{}

func (timeout) Error() string   { return "timeout" }
func (timeout) Timeout() bool   { return true }
func (timeout) Temporary() bool { return true }

func TestEscGoesBackAtEveryStep(t *testing.T) {
	f := newForgetful()
	m := toNewPassword(f.model(boardSizes[0]))
	m = keys(m, "esc")
	says(t, m, "That code is used up. Press enter to send a new one.", "alex@tpom.test")
	if m.screen != resetEmailScreen || m.reset.token.AccessToken != "" {
		t.Fatalf("screen %d, token %q", m.screen, m.reset.token.AccessToken)
	}
	// Its code is taken, so none is pretended to be on the way.
	m = keys(m, "enter")
	says(t, m, "A new code can be sent in 60 seconds.")
	if m.screen != resetEmailScreen || len(f.sent) != 1 {
		t.Fatalf("screen %d, sent %d", m.screen, len(f.sent))
	}
	f.clock = f.clock.Add(time.Minute)
	m = keys(m, "enter")
	if m.screen != resetCodeScreen || len(f.sent) != 2 {
		t.Fatalf("screen %d, sent %d", m.screen, len(f.sent))
	}
	m = keys(m, "esc")
	if m.screen != resetEmailScreen {
		t.Fatalf("from the code: screen %d", m.screen)
	}
	m = keys(m, "esc")
	if m.screen != credsScreen || m.fields[0].Value() != "alex@tpom.test" || m.fields[1].Value() != "" || m.focus != 1 {
		t.Fatalf("to sign in: screen %d:\n%s", m.screen, m.View())
	}
	m = keys(m, "esc")
	if m.screen != chooseScreen || len(f.signedIn) != 0 {
		t.Errorf("screen %d, signed in %d", m.screen, len(f.signedIn))
	}
}

// Whatever is pressed and whatever the server answers, the sign-in of a code is
// handed over only right after its new password was saved, and is held on no
// screen but the one that asks for that password.
func TestNoSignInBeforeTheNewPasswordIsSaved(t *testing.T) {
	keyPool := []string{"enter", "enter", "enter", "esc", "tab", "ctrl+r", "ctrl+f", "ctrl+u",
		"123456", "000000", "brandnew1", "brandnew1", "five5", "s", "a@tpom.test"}
	failures := []error{nil, nil, errDial,
		refusal(422, "same_password", "no"), refusal(403, "otp_expired", "no"), refusal(500, "", "")}
	signedIn, saved := 0, 0
	for seed := range 1500 {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		f := newForgetful()
		d := f.deps()
		d.SendCode = func(string) error { return failures[r.IntN(len(failures))] }
		d.CheckCode = func(string, string) (api.AuthToken, error) {
			if err := failures[r.IntN(len(failures))]; err != nil {
				return api.AuthToken{}, err
			}
			return api.AuthToken{AccessToken: "from-code"}, nil
		}
		justSaved := false
		d.SetPassword = func(tok api.AuthToken, _, _ string) error {
			err := failures[r.IntN(len(failures))]
			justSaved = err == nil && tok.AccessToken == "from-code"
			if justSaved {
				saved++
			}
			return err
		}
		d.SignedIn = func(tok api.AuthToken) (Client, string, error) {
			if tok.AccessToken == "from-code" {
				if !justSaved {
					t.Fatalf("seed %d: signed in with no new password saved", seed)
				}
				justSaved = false
				signedIn++
			}
			return f.account, "", nil
		}
		m := New(d, false)
		m.now = func() time.Time { return f.clock }
		press := func(keys ...string) {
			for _, k := range keys {
				msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
				switch k {
				case "enter":
					msg = tea.KeyMsg{Type: tea.KeyEnter}
				case "esc":
					msg = tea.KeyMsg{Type: tea.KeyEsc}
				case "tab":
					msg = tea.KeyMsg{Type: tea.KeyTab}
				}
				next, cmd := m.Update(msg)
				m = next.(Model)
				// Only a request is waited for, not the cursor's blink.
				for m.busy && cmd != nil {
					next, cmd = m.Update(cmd())
					m = next.(Model)
				}
				if m.screen != resetPasswordScreen && m.reset.token.AccessToken != "" {
					t.Fatalf("seed %d: the sign-in of the code is held on screen %d", seed, m.screen)
				}
			}
		}
		press("s", "a@tpom.test")
		for range 40 {
			f.clock = f.clock.Add(time.Duration(r.IntN(40)) * time.Second)
			if m.screen == setupScreen || m.screen == loadingScreen {
				break
			}
			if r.IntN(2) == 0 {
				press(keyPool[r.IntN(len(keyPool))])
				continue
			}
			switch m.screen { // the step a person means to take
			case chooseScreen:
				press("s")
			case credsScreen:
				press("ctrl+f")
			case resetEmailScreen:
				press("enter")
			case resetCodeScreen:
				press("ctrl+u", "123456", "enter")
			case resetPasswordScreen:
				if m.focus == 1 {
					press("tab")
				}
				press("ctrl+u", "brandnew1", "tab", "ctrl+u", "brandnew1", "enter")
			}
		}
	}
	if signedIn == 0 || signedIn != saved {
		t.Errorf("%d passwords saved, %d sign-ins", saved, signedIn)
	}
	t.Logf("%d passwords saved over 1500 runs", saved)
}

func TestSavedPasswordButNoSignIn(t *testing.T) {
	f := newForgetful()
	f.signInErr = errors.New("saving the sign-in: disk full")
	m := choosePassword(toNewPassword(f.model(boardSizes[0])), "brandnew1", "brandnew1")
	says(t, m, "your new password is saved, but saving the sign-in: disk full")
	if m.screen != credsScreen || m.fields[0].Value() != "alex@tpom.test" || len(m.fields) != 2 {
		t.Errorf("screen %d:\n%s", m.screen, m.View())
	}
}
