package api

// A forgotten password: the server mails a code, the code gives a sign-in, and
// that sign-in sets a new password. The sign-in is kept in memory only; the
// caller saves it once the new password is saved.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// authPost asks the sign-in server, without a sign-in.
func authPost(path string, body map[string]string) ([]byte, error) {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request body: %w", err)
	}
	base, key, err := backend()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("POST", base+path, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, &APIError{Status: resp.StatusCode, Body: string(data)}
	}
	return data, nil
}

// SendResetCode asks the server to mail a code to email. The server answers
// the same when there is no account for the address.
func SendResetCode(email string) error {
	_, err := authPost("/auth/v1/recover", map[string]string{"email": email})
	// A code was mailed to this address less than a minute ago. To say so
	// would tell that there is an account.
	if code, msg := authRefusal(err); code == "over_email_send_rate_limit" && strings.Contains(msg, "only request this") {
		return nil
	}
	return err
}

// VerifyResetCode exchanges the mailed code for a sign-in. A code works once.
func VerifyResetCode(email, code string) (AuthToken, error) {
	data, err := authPost("/auth/v1/verify", map[string]string{"type": "recovery", "email": email, "token": code})
	if err != nil {
		return AuthToken{}, err
	}
	var resp authResponse
	if err := json.Unmarshal(data, &resp); err != nil || resp.AccessToken == "" {
		return AuthToken{}, errors.New("the server's answer could not be read")
	}
	return AuthToken{AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken, Email: resp.User.Email}, nil
}

// PasswordUnsure is what PasswordFailure says when the reply was lost.
const PasswordUnsure = "tpom does not know whether the password was changed. Try again."

// ResetExpired is what ResetPasswordFailure says when the code's sign-in has
// run out, so that only a new code helps.
const ResetExpired = "This took too long. Ask for a new code."

// SetResetPassword gives the account of t, a sign-in from VerifyResetCode, a
// new password. unsure is the password of an earlier try whose reply was
// lost: the server saying that it is the password already means that try
// saved it.
func SetResetPassword(t AuthToken, password, unsure string) error {
	err := NewClientWithToken(t.AccessToken).SetPassword(password)
	if code, _ := authRefusal(err); code == "same_password" && password == unsure {
		return nil
	}
	return err
}

const (
	noAnswer   = "No answer from the server. Try again."
	tooMany    = "Too many tries. Wait a minute and try again."
	badAddress = "That email address does not look right."
)

// neverLeft reports that a request failed before it left this computer.
func neverLeft(err error) bool {
	var dial *net.OpError
	return errors.As(err, &dial) && dial.Op == "dial"
}

// SendFailure says why SendResetCode failed.
func SendFailure(err error) string {
	code, _ := authRefusal(err)
	var apiErr *APIError
	var netErr net.Error
	errors.As(err, &apiErr)
	switch {
	// 500 is what the server says when its mail does not go out, the other
	// code when it has no mail service of its own.
	case code == "email_address_not_authorized", apiErr != nil && apiErr.Status == 500:
		return common.NoMail
	case apiErr != nil && apiErr.Status == 429:
		return tooMany
	case code == "validation_failed", code == "email_address_invalid":
		return badAddress
	case apiErr != nil && apiErr.Status > 500:
		return noAnswer
	case neverLeft(err):
		return "No connection. No code was sent."
	case errors.As(err, &netErr), errors.Is(err, io.ErrUnexpectedEOF):
		return noAnswer
	}
	return "No code was sent: " + Reason(err)
}

// CodeFailure says why VerifyResetCode failed.
func CodeFailure(err error) string {
	code, msg := authRefusal(err)
	var apiErr *APIError
	var netErr net.Error
	errors.As(err, &apiErr)
	switch {
	// The server says the same for all three.
	case code == "otp_expired":
		return "That code is wrong, has expired or was already used."
	case apiErr != nil && apiErr.Status == 429:
		return tooMany
	case apiErr != nil && apiErr.Status >= 500:
		return noAnswer
	case neverLeft(err):
		return "No connection. Try again."
	case errors.As(err, &netErr), errors.Is(err, io.ErrUnexpectedEOF):
		return noAnswer
	case msg != "":
		return "The code was not taken: " + msg
	}
	return "The code was not taken: " + Reason(err)
}

// ResetPasswordFailure says why SetResetPassword failed.
func ResetPasswordFailure(err error) string {
	code, _ := authRefusal(err)
	var apiErr *APIError
	errors.As(err, &apiErr)
	switch {
	case code == "same_password":
		return "That is already your password. Choose a different one."
	case apiErr != nil && apiErr.Status == 429:
		return tooMany
	case apiErr != nil && oldSignIn(apiErr.Status, []byte(apiErr.Body)):
		return ResetExpired
	}
	return PasswordFailure(err)
}
