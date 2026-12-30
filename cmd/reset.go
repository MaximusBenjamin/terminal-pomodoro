package cmd

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// resetDeps are the terminal and the server, to tpom reset-password.
type resetDeps struct {
	line   func(prompt string) (string, error)
	secret func(prompt string) (string, error) // typed without being shown
	out    io.Writer
	now    func() time.Time
	send   func(email string) error
	check  func(email, code string) (api.AuthToken, error)
	set    func(t api.AuthToken, password, unsure string) error
}

var resetCmd = &cobra.Command{
	Use:   "reset-password",
	Short: "Set a new password with a code sent to your email",
	RunE: func(cmd *cobra.Command, args []string) error {
		email, _ := cmd.Flags().GetString("email")
		cmd.SilenceUsage = true
		token, err := resetPassword(email, resetDeps{
			line: func(prompt string) (string, error) {
				fmt.Fprint(os.Stderr, prompt)
				return readLine(os.Stdin)
			},
			secret: func(prompt string) (string, error) {
				fmt.Fprint(os.Stderr, prompt)
				pw, err := term.ReadPassword(int(syscall.Stdin))
				fmt.Fprintln(os.Stderr)
				return string(pw), err
			},
			out:   os.Stdout,
			now:   time.Now,
			send:  api.SendResetCode,
			check: api.VerifyResetCode,
			set:   api.SetResetPassword,
		})
		if err != nil {
			return err
		}
		if err := api.SaveAuth(token); err != nil {
			return fmt.Errorf("your new password is saved, but saving the sign-in failed: %w", err)
		}
		fmt.Printf("Logged in as %s\n", token.Email)
		reportOfflineMove()
		return nil
	},
}

func init() {
	resetCmd.Flags().StringP("email", "e", "", "Email address")
	rootCmd.AddCommand(resetCmd)
}

// readLine reads one line, and nothing after it: the password that follows is
// read from the terminal itself.
func readLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n > 0 {
			if b[0] == '\n' {
				return strings.TrimSpace(string(line)), nil
			}
			line = append(line, b[0])
		}
		if err != nil {
			return "", errors.New("stopped: nothing was changed")
		}
	}
}

// resetPassword asks for a code by mail, then for the code and a new
// password. It returns the sign-in of the account once the password is saved.
func resetPassword(email string, d resetDeps) (api.AuthToken, error) {
	var none api.AuthToken
	var err error
	if email == "" {
		if email, err = d.line("Email: "); err != nil {
			return none, err
		}
	}
	if email == "" {
		return none, errors.New("email is required")
	}
	send := func() error {
		if err := d.send(email); err != nil {
			return errors.New(api.SendFailure(err))
		}
		fmt.Fprintf(d.out, "If there is an account for %s, a code is on its way. It works for 15 minutes.\n", email)
		return nil
	}
	if err := send(); err != nil {
		return none, err
	}
	sent := d.now()

	var token api.AuthToken
	for token.AccessToken == "" {
		code, err := d.line("Code from the mail (r sends a new one): ")
		if err != nil {
			return none, err
		}
		switch code = strings.ReplaceAll(code, " ", ""); {
		case code == "":
		case strings.EqualFold(code, "r"):
			if left := time.Minute - d.now().Sub(sent); left > 0 {
				fmt.Fprintf(d.out, "A new code can be sent in %d seconds.\n", int(math.Ceil(left.Seconds())))
			} else if err := send(); err != nil {
				fmt.Fprintln(d.out, err)
			} else {
				sent = d.now()
			}
		default:
			if token, err = d.check(email, code); err != nil {
				fmt.Fprintln(d.out, api.CodeFailure(err))
				token = none
			}
		}
	}

	unsure := ""
	for {
		pw, err := d.secret("New password: ")
		if err != nil {
			return none, fmt.Errorf("reading password: %w", err)
		}
		if len(pw) < 6 {
			fmt.Fprintln(d.out, "Use a password of at least 6 characters.")
			continue
		}
		again, err := d.secret("New password again: ")
		if err != nil {
			return none, fmt.Errorf("reading password: %w", err)
		}
		if again != pw {
			fmt.Fprintln(d.out, "The passwords do not match. Type it again.")
			continue
		}
		if err := d.set(token, pw, unsure); err != nil {
			text := api.ResetPasswordFailure(err)
			if text == api.ResetExpired {
				return none, errors.New(text)
			}
			if text == api.PasswordUnsure {
				unsure = pw
			}
			fmt.Fprintln(d.out, text)
			continue
		}
		fmt.Fprintln(d.out, common.NewPasswordSet)
		return token, nil
	}
}
