package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// AuthToken holds the authentication credentials.
type AuthToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Email        string `json:"email"`
}

// authFilePath returns the path to auth.json in DataDir (~/.pomo).
func authFilePath() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "auth.json"), nil
}

// lockAuth keeps every other window from renewing, saving or removing the
// sign-in until the lock is freed.
func lockAuth() (path string, lock *fileLock, err error) {
	if path, err = authFilePath(); err != nil {
		return "", nil, err
	}
	lock, err = lockFile(lockPath(path, ".lock"))
	return path, lock, err
}

// SaveAuth writes the auth token to ~/.pomo/auth.json.
func SaveAuth(token AuthToken) error {
	path, lock, err := lockAuth()
	if err != nil {
		return err
	}
	defer lock.Unlock()
	return writeAuth(path, token)
}

// writeAuth is SaveAuth for a caller that holds the lock.
func writeAuth(path string, token AuthToken) error {
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling auth token: %w", err)
	}
	if err := writeFileAtomic(path, data, true); err != nil {
		return fmt.Errorf("writing auth file: %w", err)
	}
	return nil
}

// LoadAuth reads the auth token from ~/.pomo/auth.json.
func LoadAuth() (AuthToken, error) {
	path, err := authFilePath()
	if err != nil {
		return AuthToken{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return AuthToken{}, fmt.Errorf("reading auth file: %w", err)
	}

	var token AuthToken
	if err := json.Unmarshal(data, &token); err != nil {
		return AuthToken{}, fmt.Errorf("decoding auth file: %w", err)
	}

	if token.AccessToken == "" {
		return AuthToken{}, fmt.Errorf("no access token found")
	}

	return token, nil
}

// IsLoggedIn checks if there is a valid auth token stored.
func IsLoggedIn() bool {
	token, err := LoadAuth()
	return err == nil && token.AccessToken != ""
}

// HadAccount reports whether somebody has signed in on this computer. Every
// sign-in and sign-out leaves auth.lock behind, which is never deleted;
// auth.json covers a sign-in from before there were lock files.
func HadAccount() bool {
	path, err := authFilePath()
	if err != nil {
		return true
	}
	for _, p := range []string{path, lockPath(path, ".lock")} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// Logout removes the stored auth token.
func Logout() error {
	path, lock, err := lockAuth()
	if err != nil {
		return err
	}
	defer lock.Unlock()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing auth file: %w", err)
	}
	return nil
}

// authResponse is the JSON response from Supabase GoTrue API.
type authResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	User         struct {
		Email string `json:"email"`
	} `json:"user"`
	ErrorMessage    string `json:"error"`
	ErrorDesc       string `json:"error_description"`
	Msg             string `json:"msg"`
}

// Login authenticates with Supabase GoTrue and returns the auth token.
func Login(email, password string) (AuthToken, error) {
	body := map[string]string{
		"email":    email,
		"password": password,
	}
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return AuthToken{}, fmt.Errorf("marshaling login body: %w", err)
	}

	base, key, err := backend()
	if err != nil {
		return AuthToken{}, err
	}
	url := base + "/auth/v1/token?grant_type=password"
	req, err := http.NewRequest("POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return AuthToken{}, fmt.Errorf("creating login request: %w", err)
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return AuthToken{}, fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return AuthToken{}, fmt.Errorf("reading login response: %w", err)
	}

	if resp.StatusCode != 200 {
		var errResp authResponse
		if json.Unmarshal(data, &errResp) == nil && errResp.ErrorDesc != "" {
			return AuthToken{}, fmt.Errorf("login failed: %s", errResp.ErrorDesc)
		}
		if json.Unmarshal(data, &errResp) == nil && errResp.Msg != "" {
			return AuthToken{}, fmt.Errorf("login failed: %s", errResp.Msg)
		}
		return AuthToken{}, fmt.Errorf("login failed (status %d): %s", resp.StatusCode, string(data))
	}

	var authResp authResponse
	if err := json.Unmarshal(data, &authResp); err != nil {
		return AuthToken{}, fmt.Errorf("decoding login response: %w", err)
	}

	token := AuthToken{
		AccessToken:  authResp.AccessToken,
		RefreshToken: authResp.RefreshToken,
		Email:        authResp.User.Email,
	}
	return token, nil
}

var (
	errSessionExpired = errors.New("session expired, please run: tpom login")
	errSignedOut      = errors.New("You signed out in another window.")
	errNoConnection   = errors.New("no connection")
)

// renewAuth returns a sign-in of account to use in place of the access token
// stale. It is the only way a sign-in is renewed. One window does it at a
// time, and looks in auth.json first: a refresh token works once, and using a
// spent one ends the sign-in. A failure leaves auth.json as it was.
//
// unsaved is a sign-in this window has but could not write (a full disk), and
// instead is the access token that auth.json still held then. While it does,
// the file is behind: its refresh token is spent, and unsaved is renewed.
func renewAuth(stale, account string, unsaved AuthToken, instead string) (renewed AuthToken, saved bool, err error) {
	path, lock, err := lockAuth()
	if err != nil {
		return AuthToken{}, false, err
	}
	defer lock.Unlock()

	auth, err := LoadAuth()
	if errors.Is(err, os.ErrNotExist) || err == nil && userIDFromJWT(auth.AccessToken) != account {
		return AuthToken{}, false, errSignedOut
	}
	if err != nil {
		return AuthToken{}, false, err
	}
	if instead != "" && auth.AccessToken == instead {
		unsaved.Email = auth.Email
		auth = unsaved
	}
	if auth.AccessToken != stale {
		return auth, true, nil // another window has renewed it
	}
	renewed, err = refreshWithToken(auth.RefreshToken)
	if err != nil {
		return AuthToken{}, false, err
	}
	renewed.Email = auth.Email
	// The server has spent the old refresh token, so the new one is used even
	// if it cannot be saved.
	return renewed, writeAuth(path, renewed) == nil, nil
}

// refreshWithToken exchanges a refresh token for a new access + refresh token
// pair. Only a refusal by the sign-in server means the sign-in has expired;
// anything else counts as no connection, and can be tried again.
func refreshWithToken(refreshToken string) (AuthToken, error) {
	body := map[string]string{
		"refresh_token": refreshToken,
	}
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return AuthToken{}, fmt.Errorf("marshaling refresh body: %w", err)
	}

	base, key, err := backend()
	if err != nil {
		return AuthToken{}, err
	}
	url := base + "/auth/v1/token?grant_type=refresh_token"
	req, err := http.NewRequest("POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return AuthToken{}, fmt.Errorf("creating refresh request: %w", err)
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return AuthToken{}, errNoConnection
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case 200:
	case 400, 401, 403:
		return AuthToken{}, errSessionExpired
	default:
		return AuthToken{}, errNoConnection
	}

	var authResp authResponse
	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil || authResp.AccessToken == "" || authResp.RefreshToken == "" {
		return AuthToken{}, errNoConnection
	}
	return AuthToken{AccessToken: authResp.AccessToken, RefreshToken: authResp.RefreshToken}, nil
}

// Register creates a new account with Supabase GoTrue and returns the auth token.
func Register(email, password string) (AuthToken, error) {
	body := map[string]string{
		"email":    email,
		"password": password,
	}
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return AuthToken{}, fmt.Errorf("marshaling signup body: %w", err)
	}

	base, key, err := backend()
	if err != nil {
		return AuthToken{}, err
	}
	url := base + "/auth/v1/signup"
	req, err := http.NewRequest("POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return AuthToken{}, fmt.Errorf("creating signup request: %w", err)
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return AuthToken{}, fmt.Errorf("signup request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return AuthToken{}, fmt.Errorf("reading signup response: %w", err)
	}

	if resp.StatusCode != 200 {
		var errResp authResponse
		if json.Unmarshal(data, &errResp) == nil && errResp.Msg != "" {
			return AuthToken{}, fmt.Errorf("signup failed: %s", errResp.Msg)
		}
		if json.Unmarshal(data, &errResp) == nil && errResp.ErrorDesc != "" {
			return AuthToken{}, fmt.Errorf("signup failed: %s", errResp.ErrorDesc)
		}
		return AuthToken{}, fmt.Errorf("signup failed (status %d): %s", resp.StatusCode, string(data))
	}

	var authResp authResponse
	if err := json.Unmarshal(data, &authResp); err != nil {
		return AuthToken{}, fmt.Errorf("decoding signup response: %w", err)
	}

	// If the response includes an access token, use it directly (auto-confirm enabled).
	if authResp.AccessToken != "" {
		token := AuthToken{
			AccessToken:  authResp.AccessToken,
			RefreshToken: authResp.RefreshToken,
			Email:        authResp.User.Email,
		}
		return token, nil
	}

	// Otherwise, try logging in (email confirmation may be disabled).
	return Login(email, password)
}
