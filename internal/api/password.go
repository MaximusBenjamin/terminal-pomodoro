package api

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
)

// SetPassword gives the signed-in account a new password. The server then ends
// every other sign-in of it. PasswordFailure says what a failure means.
func (c *Client) SetPassword(password string) error {
	send := func() error {
		_, err := c.doRequest("PUT", "/auth/v1/user", map[string]string{"password": password}, nil)
		return err
	}
	access, _ := c.tokens()
	err := send()
	// To an old sign-in this server answers 403, not the 401 that renews it.
	if code, _ := authRefusal(err); code == "bad_jwt" || code == "session_not_found" {
		if err = c.renew(access); err == nil {
			err = send()
		}
	}
	return err
}

// authRefusal is the sign-in server's name and message for what it refused, ""
// when err is not a reply of it.
func authRefusal(err error) (code, msg string) {
	var apiErr *APIError
	var body struct {
		Code string `json:"error_code"`
		Msg  string `json:"msg"`
	}
	if errors.As(err, &apiErr) && json.Unmarshal([]byte(apiErr.Body), &body) == nil {
		return body.Code, body.Msg
	}
	return "", ""
}

// PasswordFailure says why SetPassword failed.
func PasswordFailure(err error) string {
	const unknown = "tpom does not know whether the password was changed. Try again."
	code, msg := authRefusal(err)
	var apiErr *APIError
	var dial *net.OpError
	var netErr net.Error
	switch {
	case code == "same_password":
		return "That is already your password."
	case code == "weak_password":
		return msg
	case code == "reauthentication_needed", strings.HasPrefix(code, "current_password_"):
		return "The server does not allow this here."
	case errors.As(err, &apiErr) && apiErr.Status >= 500:
		return unknown
	case apiErr != nil:
		if msg == "" {
			msg = Reason(err)
		}
		return "Not changed: " + msg
	case errors.Is(err, errNoConnection), errors.As(err, &dial) && dial.Op == "dial":
		return "Not changed: no connection." // it never left this computer
	case errors.As(err, &netErr), errors.Is(err, io.ErrUnexpectedEOF):
		return unknown
	}
	return "Not changed: " + err.Error()
}

// WrongPassword reports whether Login failed for the email or the password.
func WrongPassword(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "invalid login credentials") || strings.Contains(text, "invalid_grant")
}
