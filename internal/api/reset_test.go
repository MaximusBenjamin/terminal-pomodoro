package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// resetServer answers the three requests of a forgotten password as the
// sign-in server does.
type resetServer struct {
	password string
	mode     string // "lost": stored, no reply; "429 code message": a refusal
}

func (s *resetServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct{ Type, Email, Token, Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	refuse := func(status int, code, msg string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"code":%d,"error_code":%q,"msg":%q}`, status, code, msg)
	}
	if f := strings.SplitN(s.mode, " ", 3); len(f) == 3 {
		status := 0
		fmt.Sscan(f[0], &status)
		refuse(status, f[1], f[2])
		return
	}
	switch r.URL.Path {
	case "/auth/v1/recover":
		w.Write([]byte(`{}`))
	case "/auth/v1/verify":
		if body.Type != "recovery" || body.Email != "a@tpom.test" || body.Token != "123456" {
			refuse(403, "otp_expired", "Token has expired or is invalid")
			return
		}
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"refresh-1","user":{"email":"a@tpom.test"}}`, testToken("code"))
	case "/auth/v1/user":
		switch {
		case r.Method != "PUT" || r.Header.Get("Authorization") != "Bearer "+testToken("code"):
			refuse(403, "bad_jwt", "invalid JWT")
		case body.Password == s.password:
			refuse(422, "same_password", "New password should be different from the old password.")
		default:
			s.password = body.Password
			if s.mode == "lost" {
				panic(http.ErrAbortHandler)
			}
			w.Write([]byte(`{}`))
		}
	default:
		w.WriteHeader(404)
	}
}

func startReset(t *testing.T) (*resetServer, *httptest.Server, string) {
	s := &resetServer{password: "old-secret"}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	home := testhome.New(t)
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "made-up-key")
	return s, srv, home
}

func TestForgottenPasswordRequests(t *testing.T) {
	s, _, home := startReset(t)
	if err := SendResetCode("a@tpom.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyResetCode("a@tpom.test", "999999"); CodeFailure(err) != "That code is wrong, has expired or was already used." || strings.Contains(err.Error(), "999999") {
		t.Errorf("wrong code: %v", err)
	}
	tok, err := VerifyResetCode("a@tpom.test", "123456")
	if err != nil || tok != (AuthToken{AccessToken: testToken("code"), RefreshToken: "refresh-1", Email: "a@tpom.test"}) {
		t.Fatalf("%+v %v", tok, err)
	}
	err = SetResetPassword(tok, "old-secret", "")
	if err == nil || ResetPasswordFailure(err) != "That is already your password. Choose a different one." {
		t.Errorf("the old password: %v", err)
	}
	s.mode = "lost"
	err = SetResetPassword(tok, "new-secret-1", "")
	if ResetPasswordFailure(err) != PasswordUnsure || strings.Contains(err.Error(), "new-secret-1") {
		t.Errorf("lost reply: %v", err)
	}
	s.mode = ""
	if err := SetResetPassword(tok, "new-secret-1", "new-secret-1"); err != nil || s.password != "new-secret-1" {
		t.Errorf("after a lost reply: %v, server has %q", err, s.password)
	}
	// Nothing of it is on this computer: the caller saves the sign-in.
	for _, secret := range []string{testToken("code"), "refresh-1", "123456", "new-secret-1"} {
		noFileHolds(t, home, secret)
	}
}

func TestForgottenPasswordRefusals(t *testing.T) {
	for mode, want := range map[string]struct{ send, check, set string }{
		"400 email_address_not_authorized no": {send: common.NoMail},
		"500 unexpected_failure Error sending recovery email": {common.NoMail,
			"No answer from the server. Try again.", PasswordUnsure},
		"429 over_email_send_rate_limit email rate limit exceeded": {"Too many tries. Wait a minute and try again.",
			"Too many tries. Wait a minute and try again.", "Too many tries. Wait a minute and try again."},
		"400 validation_failed bad":               {send: "That email address does not look right.", check: "The code was not taken: bad"},
		"503 x down":                              {send: "No answer from the server. Try again.", check: "No answer from the server. Try again."},
		"403 bad_jwt expired":                     {set: "This took too long. Ask for a new code."},
		"422 weak_password Too short a password.": {set: "Too short a password."},
		// A code was mailed less than a minute ago: the same as sending one,
		// which is what an address without an account gets.
		"429 over_email_send_rate_limit For security purposes, you can only request this after 30 seconds.": {send: "sent"},
	} {
		s, _, _ := startReset(t)
		s.mode = mode
		if want.send != "" {
			got := "sent"
			if err := SendResetCode("a@tpom.test"); err != nil {
				got = SendFailure(err)
			}
			if got != want.send {
				t.Errorf("%s: sending says %q", mode, got)
			}
		}
		if want.check != "" {
			if _, err := VerifyResetCode("a@tpom.test", "123456"); CodeFailure(err) != want.check {
				t.Errorf("%s: the code says %q", mode, CodeFailure(err))
			}
		}
		if want.set != "" {
			err := SetResetPassword(AuthToken{AccessToken: testToken("code")}, "new-secret-1", "")
			if ResetPasswordFailure(err) != want.set {
				t.Errorf("%s: the password says %q", mode, ResetPasswordFailure(err))
			}
		}
	}
}

func TestForgottenPasswordWithoutConnection(t *testing.T) {
	_, srv, _ := startReset(t)
	srv.Close()
	if got := SendFailure(SendResetCode("a@tpom.test")); got != "No connection. No code was sent." {
		t.Errorf("sending: %q", got)
	}
	_, err := VerifyResetCode("a@tpom.test", "123456")
	if got := CodeFailure(err); got != "No connection. Try again." {
		t.Errorf("code: %q", got)
	}
	err = SetResetPassword(AuthToken{AccessToken: testToken("code")}, "new-secret-1", "")
	if got := ResetPasswordFailure(err); got != "Not changed: no connection." {
		t.Errorf("password: %q", got)
	}
}

// A reply lost after the request went out may have been acted on.
func TestForgottenPasswordReplyLost(t *testing.T) {
	lost := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer lost.Close()
	testhome.New(t)
	t.Setenv(EnvSupabaseURL, lost.URL)
	t.Setenv(EnvSupabaseAnonKey, "made-up-key")
	err := SendResetCode("a@tpom.test")
	_, verr := VerifyResetCode("a@tpom.test", "123456")
	for _, got := range []string{SendFailure(err), CodeFailure(verr)} {
		if got != "No answer from the server. Try again." {
			t.Errorf("says %q", got)
		}
	}
}
