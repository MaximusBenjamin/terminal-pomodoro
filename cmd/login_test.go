package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/spf13/cobra"
)

// tpom login says what to do about a forgotten password, after a wrong one only.
func TestLoginSaysWhatToDoWhenForgotten(t *testing.T) {
	c := &cobra.Command{}
	got := loginFailed(c, errors.New("login failed: Invalid login credentials")).Error()
	if got != "Wrong email or password.\n"+common.ForgotPasswordCommand || !c.SilenceUsage {
		t.Errorf("wrong password: %q, usage silenced %v", got, c.SilenceUsage)
	}
	got = loginFailed(&cobra.Command{}, errors.New("login request failed: no route to host")).Error()
	if strings.Contains(got, "Forgot") || !strings.Contains(got, "no route to host") {
		t.Errorf("no connection: %q", got)
	}
}
