package cmd

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// terminal plays a person at tpom reset-password: what they type, and what the
// server answers, in order.
type terminal struct {
	typed                     []string
	sendErr, checkErr, setErr []error
	out                       strings.Builder
	clock                     time.Time
	sent                      int
	set, unsure               []string
}

func (p *terminal) deps() resetDeps {
	read := func(prompt string) (string, error) {
		if len(p.typed) == 0 {
			return "", errors.New("stopped")
		}
		line := p.typed[0]
		p.typed = p.typed[1:]
		if line == "wait" {
			p.clock = p.clock.Add(time.Minute)
			line, p.typed = p.typed[0], p.typed[1:]
		}
		p.out.WriteString(prompt + "\n")
		return line, nil
	}
	next := func(errs *[]error) error {
		if len(*errs) == 0 {
			return nil
		}
		err := (*errs)[0]
		*errs = (*errs)[1:]
		return err
	}
	return resetDeps{
		line: read, secret: read, out: &p.out,
		now: func() time.Time { return p.clock },
		send: func(string) error {
			p.sent++
			return next(&p.sendErr)
		},
		check: func(email, code string) (api.AuthToken, error) {
			if err := next(&p.checkErr); err != nil {
				return api.AuthToken{}, err
			}
			return api.AuthToken{AccessToken: "from-code " + email + " " + code}, nil
		},
		set: func(_ api.AuthToken, pw, unsure string) error {
			p.set, p.unsure = append(p.set, pw), append(p.unsure, unsure)
			return next(&p.setErr)
		},
	}
}

func TestResetPasswordAtATerminal(t *testing.T) {
	refused := func(status int, code string) error {
		return &api.APIError{Status: status, Body: `{"error_code":"` + code + `","msg":"no"}`}
	}
	p := &terminal{
		typed: []string{"a@tpom.test", "r", "", "000000", "wait", "r", "123 456",
			"five5", "brandnew1", "brandnew2", "old-secret", "old-secret", "brandnew1", "brandnew1"},
		checkErr: []error{refused(403, "otp_expired")},
		setErr:   []error{refused(422, "same_password")},
	}
	tok, err := resetPassword("", p.deps())
	if err != nil || tok.AccessToken != "from-code a@tpom.test 123456" {
		t.Fatalf("%+v %v\n%s", tok, err, p.out.String())
	}
	for _, want := range []string{
		"If there is an account for a@tpom.test, a code is on its way. It works for 15 minutes.",
		"A new code can be sent in 60 seconds.",
		"That code is wrong, has expired or was already used.",
		"Use a password of at least 6 characters.",
		"The passwords do not match. Type it again.",
		"That is already your password. Choose a different one.",
		common.NewPasswordSet,
	} {
		if !strings.Contains(p.out.String(), want) {
			t.Errorf("no %q:\n%s", want, p.out.String())
		}
	}
	if p.sent != 2 || !slices.Equal(p.set, []string{"old-secret", "brandnew1"}) {
		t.Errorf("sent %d, set %q", p.sent, p.set)
	}
}

func TestResetPasswordGivesNoSignInBeforeThePasswordIsSaved(t *testing.T) {
	p := &terminal{typed: []string{"123456", "brandnew1", "brandnew1", "brandnew1", "brandnew1"},
		setErr: []error{io.ErrUnexpectedEOF, errors.New("x")}}
	tok, err := resetPassword("a@tpom.test", p.deps()) // the person stops
	if err == nil || tok.AccessToken != "" {
		t.Fatalf("%+v %v", tok, err)
	}
	if !strings.Contains(p.out.String(), api.PasswordUnsure) || !slices.Equal(p.unsure, []string{"", "brandnew1"}) {
		t.Errorf("unsure %q:\n%s", p.unsure, p.out.String())
	}
}

// Once the code's sign-in has run out no password can be saved with it.
func TestResetPasswordEndsWhenTheCodeHasRunOut(t *testing.T) {
	p := &terminal{typed: []string{"123456", "brandnew1", "brandnew1"},
		setErr: []error{&api.APIError{Status: 403, Body: `{"error_code":"bad_jwt"}`}}}
	tok, err := resetPassword("a@tpom.test", p.deps())
	if tok.AccessToken != "" || err == nil || err.Error() != api.ResetExpired {
		t.Errorf("%+v %v", tok, err)
	}
}

func TestResetPasswordWithoutMail(t *testing.T) {
	p := &terminal{sendErr: []error{&api.APIError{Status: 500, Body: `{}`}}}
	tok, err := resetPassword("a@tpom.test", p.deps())
	if tok.AccessToken != "" || err == nil || err.Error() != common.NoMail || strings.Contains(p.out.String(), "on its way") {
		t.Errorf("%v:\n%s", err, p.out.String())
	}
}

func TestResetPasswordIsFound(t *testing.T) {
	if c, _, err := rootCmd.Find([]string{"reset-password"}); err != nil || c != resetCmd {
		t.Errorf("no command: %v", err)
	}
	if !strings.Contains(loginCmd.Long, "tpom reset-password") || !strings.Contains(common.ForgotPasswordCommand, "tpom reset-password") {
		t.Error("tpom login does not mention it")
	}
}

func TestReadLineLeavesWhatFollows(t *testing.T) {
	r := strings.NewReader("123 456 \nsecret\n")
	line, err := readLine(r)
	rest, _ := io.ReadAll(r)
	if line != "123 456" || err != nil || string(rest) != "secret\n" {
		t.Errorf("%q %v, left %q", line, err, rest)
	}
	if _, err := readLine(strings.NewReader("")); err == nil {
		t.Error("the end of input is no line")
	}
}
