package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// passwordServer is the sign-in server, with the replies of the real one.
type passwordServer struct {
	mu       sync.Mutex
	password string
	access   string // the token now taken
	mode     string // "lost": stored, no reply; anything with a "{": the reply
	puts     int
}

func (s *passwordServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	refuse := func(status int, code, msg string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"code":%d,"error_code":%q,"msg":%q}`, status, code, msg)
	}
	if r.URL.Path == "/auth/v1/token" {
		s.access = testToken("renewed")
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"r2"}`, s.access)
		return
	}
	if r.Method != "PUT" || r.URL.Path != "/auth/v1/user" {
		w.WriteHeader(404)
		return
	}
	s.puts++
	if r.Header.Get("Authorization") != "Bearer "+s.access {
		refuse(403, "bad_jwt", "invalid JWT: unable to parse or verify signature, token has invalid claims: token is expired")
		return
	}
	var body struct{ Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case strings.HasPrefix(s.mode, "{"):
		var reply struct{ Code int }
		_ = json.Unmarshal([]byte(s.mode), &reply)
		w.WriteHeader(reply.Code)
		w.Write([]byte(s.mode))
	case body.Password == s.password:
		refuse(422, "same_password", "New password should be different from the old password.")
	default:
		s.password = body.Password
		if s.mode == "lost" {
			panic(http.ErrAbortHandler)
		}
		w.Write([]byte(`{}`))
	}
}

func testToken(name string) string {
	return name + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
}

// noFileHolds fails when a file under dir has text in it.
func noFileHolds(t *testing.T, dir, text string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), text) {
				t.Errorf("%s holds the password", path)
			}
		}
		return nil
	})
}

func TestSetPassword(t *testing.T) {
	const secret = "new-secret-1"
	start := func(t *testing.T) (*Client, *passwordServer, *httptest.Server, string) {
		s := &passwordServer{password: "old-secret", access: testToken("first")}
		srv := httptest.NewServer(s)
		t.Cleanup(srv.Close)
		home := testhome.New(t)
		t.Setenv(EnvSupabaseURL, srv.URL)
		t.Setenv(EnvSupabaseAnonKey, "made-up-key")
		if err := SaveAuth(AuthToken{AccessToken: s.access, RefreshToken: "r1"}); err != nil {
			t.Fatal(err)
		}
		c, err := NewClient()
		if err != nil {
			t.Fatal(err)
		}
		return c, s, srv, home
	}
	says := func(t *testing.T, c *Client, password, want string) {
		t.Helper()
		err := c.SetPassword(password)
		got := ""
		if err != nil {
			got = PasswordFailure(err)
		}
		if got != want || strings.Contains(fmt.Sprint(err), password) {
			t.Errorf("says %q (%v), want %q", got, err, want)
		}
	}

	t.Run("set, then the same again", func(t *testing.T) {
		c, s, _, home := start(t)
		says(t, c, secret, "")
		if s.password != secret {
			t.Errorf("server has %q", s.password)
		}
		says(t, c, secret, "That is already your password.")
		noFileHolds(t, home, secret)
	})

	t.Run("an old sign-in is renewed first", func(t *testing.T) {
		c, s, _, home := start(t)
		s.access = testToken("later")
		says(t, c, secret, "")
		if s.password != secret || s.puts != 2 {
			t.Errorf("server has %q after %d tries", s.password, s.puts)
		}
		if auth, err := LoadAuth(); err != nil || auth.AccessToken != s.access {
			t.Errorf("the renewed sign-in is not kept: %+v %v", auth, err)
		}
		noFileHolds(t, home, secret)
	})

	for reply, want := range map[string]string{
		`{"code":422,"error_code":"weak_password","msg":"Password should be at least 8 characters."}`:           "Password should be at least 8 characters.",
		`{"code":400,"error_code":"reauthentication_needed","msg":"Password update requires reauthentication"}`: "The server does not allow this here.",
		`{"code":400,"error_code":"current_password_required","msg":"Current password required"}`:               "The server does not allow this here.",
		`{"code":429,"error_code":"over_request_rate_limit","msg":"Request rate limit reached"}`:                "Not changed: Request rate limit reached",
		`{"code":500,"error_code":"unexpected_failure","msg":"boom"}`:                                           "tpom does not know whether the password was changed. Try again.",
	} {
		t.Run(want, func(t *testing.T) {
			c, s, _, _ := start(t)
			s.mode = reply
			says(t, c, secret, want)
			if s.password != "old-secret" {
				t.Errorf("server has %q", s.password)
			}
		})
	}

	t.Run("no connection", func(t *testing.T) {
		c, _, srv, _ := start(t)
		srv.Close()
		says(t, c, secret, "Not changed: no connection.")
	})

	t.Run("reply lost, then a second try", func(t *testing.T) {
		c, s, _, home := start(t)
		s.mode = "lost"
		says(t, c, secret, "tpom does not know whether the password was changed. Try again.")
		s.mode = ""
		says(t, c, secret, "That is already your password.")
		noFileHolds(t, home, secret)
	})
}
