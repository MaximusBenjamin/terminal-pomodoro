package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/app"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/board"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/timer"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/update"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/welcome"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

var appVersion string

// SetVersion sets the application version (injected at build time).
func SetVersion(v string) {
	appVersion = v
	rootCmd.Version = appVersion
}

var rootCmd = &cobra.Command{
	Use:   "tpom",
	Short: "A minimalist pomodoro timer for the terminal",
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true // what fails from here on is not the way it was typed
		return runApp()
	},
}

// runApp starts tpom: the welcome screen when nobody is signed in on this
// computer and it is not used offline, then the app. Signing in from the
// app (offline use) comes back here for the welcome screen.
func runApp() error {
	update.CleanupOld()
	stats.ReadTerminal()
	notice := ""
	wantSignIn := false
	tab := common.TimerTab // back from sign-in: the tab it was asked from
	greeting := ""         // for the first screen
	for {
		var c *api.Client
		var err error
		warning := "" // shown under the tab
		switch {
		case api.IsLoggedIn():
			if c, err = api.NewClient(); err != nil {
				return fmt.Errorf("initializing API client: %w", err)
			}
			// Signed in with `tpom login` after using tpom offline; or a window
			// in offline use was killed after the hours had moved, and only the
			// note of its run is left.
			if api.HasOfflineData() {
				fmt.Println("Moving your offline hours to your account…")
			}
			if n, w := moveAtStart(c); w != "" {
				warning = w
			} else if n != "" {
				notice = n
			}
			// Signed up with `tpom register`, or set up nowhere yet: the
			// setup questions first. Skipped when the settings cannot be
			// read.
			if setupNeeded(c, os.Stdout) {
				p := tea.NewProgram(welcome.NewSetup(welcomeDeps(), c), tea.WithAltScreen())
				final, err := p.Run()
				if err != nil {
					return err
				}
				w := final.(welcome.Model)
				if w.Outcome() != welcome.Ready {
					return nil
				}
				notice = strings.TrimSpace(notice + " " + w.Notice())
			}
		case api.HasOfflineData() && !wantSignIn:
			if c, err = api.NewOfflineClient(); err != nil {
				var damaged *api.DamagedFileError
				if errors.As(err, &damaged) {
					// Printed as it is, without cobra's "Error:" and usage.
					fmt.Fprintf(os.Stderr, "tpom cannot read your offline hours: %s\n"+
						"The file is damaged. Nothing was changed. Repair it, or rename it to start with an empty one.\n", damaged.Path)
					os.Exit(1)
				}
				return fmt.Errorf("opening the offline data: %w", err)
			}
		default:
			w, err := runWelcome(wantSignIn, greeting)
			greeting = ""
			if err != nil {
				return err
			}
			wantSignIn = false
			switch w.Outcome() {
			case welcome.Quit:
				return nil
			case welcome.KeepOffline:
				continue
			}
			c = w.Client().(*api.Client)
			notice = w.Notice()
		}

		m := app.New(c)
		m.SetNotice(notice)
		if warning != "" {
			m.AddWarning(warning)
		}
		m.StartOn(tab)
		notice, tab = "", common.TimerTab
		p := tea.NewProgram(m, tea.WithAltScreen())
		checkForUpdate(p)
		// Closing the terminal window sends SIGHUP, which would end tpom at
		// once. End the program instead, so a session in progress is saved
		// below. (On Windows closing the window arrives as SIGTERM, which
		// Bubble Tea already turns into a quit.)
		hup := make(chan os.Signal, 1)
		signal.Notify(hup, syscall.SIGHUP)
		go func() {
			if _, ok := <-hup; ok {
				p.Quit()
			}
		}()
		finalModel, runErr := p.Run()
		signal.Stop(hup)
		close(hup)
		am, _ := finalModel.(app.Model)
		// A deleted account has no session to save and no live status to clear:
		// its files go, and the first screen says so.
		if am.Deleted() {
			am.Close()
			text := deletedText(c.RemoveDeletedAccount())
			if api.IsLoggedIn() || api.HasOfflineData() { // no first screen would follow
				fmt.Println(text)
				return nil
			}
			greeting = text
			continue
		}
		unsaved := toSave(am)
		// Bubble Tea does not flush pending commands after tea.Quit, so if the
		// user quit mid-run, the published live_state is cleared here, after
		// the writes of it that still wait.
		leave := am.LeaveLive()
		finishRun(leaving{c, leave}, &am, unsaved, leave != nil, os.Stdout, os.Stderr)
		if runErr != nil {
			return endError(runErr)
		}
		if am.EditProfileRequested() {
			p := tea.NewProgram(welcome.NewEdit(welcomeDeps(), c), tea.WithAltScreen())
			if _, err := p.Run(); err != nil {
				return err
			}
			tab = common.SettingsTab
			continue
		}
		if am.SignOutRequested() {
			if err := api.Logout(); err != nil {
				return err
			}
			greeting = "Signed out of " + c.Email() + ". Your hours stay in that account."
			continue // the first screen: sign in, register or offline
		}
		if !am.SignInRequested() {
			return nil
		}
		wantSignIn, tab = true, am.Tab()
	}
}

// deletedText is what the first screen says after the account was deleted:
// what stays on this computer, and what could not be removed.
func deletedText(kept, left []string) string {
	text := "Your account is deleted."
	home, _ := os.UserHomeDir()
	list := func(title string, paths []string) {
		if len(paths) == 0 {
			return
		}
		text += "\n" + title
		for _, p := range paths {
			if rest, ok := strings.CutPrefix(p, home+string(os.PathSeparator)); ok && home != "" {
				p = filepath.Join("~", rest)
			}
			text += "\n  " + p
		}
	}
	list("Kept on this computer:", kept)
	list("Could not be removed, delete it yourself:", left)
	return text
}

// endError is what to report of the way Bubble Tea ended: nothing for SIGINT,
// which the person sent. Not ErrProgramKilled, which wraps panics too.
func endError(err error) error {
	if errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}

// setupWait is how long the start waits to learn whether setup is needed.
const setupWait = 5 * time.Second

// setupNeeded is setup.Needed for the start of the app: the server is only
// asked while it has never said that setup is done, and waited for no longer
// than setupWait.
func setupNeeded(c *api.Client, out io.Writer) bool {
	if c.SetupDone() {
		return false
	}
	fmt.Fprintln(out, "Connecting…")
	answer := make(chan bool, 1)
	go func() { answer <- setup.Needed(c) }()
	select {
	case needed := <-answer:
		return needed
	case <-time.After(setupWait):
		return false
	}
}

// quitClient is the part of api.Client that quitting uses.
type quitClient interface {
	KeepSessions([]api.NewSession) error
	SendPending() api.PendingResult
	Waiting(api.NewSession) (bool, *api.Refused)
	OverlapNote(api.NewSession) *common.Overlap
	ClearLiveState() error
}

// leaving is the client that quitting uses: what it does to the live status
// takes its turn behind the app's own writes.
type leaving struct {
	*api.Client
	leave func() error
}

func (l leaving) ClearLiveState() error { return l.leave() }

// toSave is what quitting keeps: a session not saved, unless the person chose
// to lose it (the window was closed, or "save and quit"). Under a minute it is
// only kept when asked for.
func toSave(am app.Model) []api.NewSession {
	unsaved := am.SessionToSave()
	if seconds(unsaved) < 60 && !am.SaveRequested() {
		return nil
	}
	return unsaved
}

// seconds is the length of the sessions together.
func seconds(sessions []api.NewSession) (total int) {
	for _, s := range sessions {
		total += s.ActualSeconds
	}
	return total
}

// quitWait is how long quitting waits for the server, once the session is safe
// on this computer.
const quitWait = 5 * time.Second

// finishRun ends a run of the app: the unsaved sessions, if any, are kept on
// this computer first, then sent while the live status is cleared. Closing
// tpom at any point loses nothing: the note of the run, which m holds, stays
// until they are kept.
func finishRun(c quitClient, m *app.Model, unsaved []api.NewSession, clearLive bool, out, errOut io.Writer) {
	defer m.Close() // last: until then the live status is this window's
	var kept []api.NewSession
	if len(unsaved) == 0 {
		m.DiscardOnQuit()
	} else {
		m.SavingOnQuit(unsaved)
		if err := c.KeepSessions(unsaved); err != nil {
			fmt.Fprintf(errOut, "Could not save the session: %s\n", api.Reason(err))
		} else {
			kept = unsaved
			m.DiscardOnQuit()
			fmt.Fprintln(out, "Saving your session…")
		}
	}
	done := make(chan struct{})
	why := "" // why what was kept is not sent; read once done
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		if clearLive {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = c.ClearLiveState()
			}()
		}
		if kept != nil {
			why = c.SendPending().Reason
		}
		wg.Wait()
	}()
	if kept == nil && !clearLive {
		return
	}
	reason := "" // as for no connection, when the server takes too long
	select {
	case <-done:
		reason = why
	case <-time.After(quitWait):
	}
	if kept == nil {
		return
	}
	length := board.FormatHours(float64(seconds(kept)) / 3600)
	if seconds(kept) < 60 {
		length = "under a minute"
	}
	// One run can be several sessions: any of them refused, cut or still
	// waiting is what gets said.
	var waiting int
	var refused *api.Refused
	var cut []string
	for _, s := range kept {
		w, r := c.Waiting(s)
		if w {
			waiting++
		}
		if refused == nil {
			refused = r
		}
		if note := c.OverlapNote(s); note != nil {
			cut = append(cut, note.Text())
		}
	}
	if refused != nil {
		fmt.Fprintln(out, refused.Text())
		return
	}
	for _, text := range cut {
		fmt.Fprintln(out, text)
	}
	switch {
	case waiting > 0 && reason != "":
		fmt.Fprintln(out, common.WaitingText(waiting, reason))
	case waiting > 0:
		fmt.Fprintf(out, "Your session (%s) is kept on this computer. It goes to your account when tpom next has internet.\n", length)
	case cut == nil:
		fmt.Fprintf(out, "Saved your session (%s).\n", length)
	}
}

// offlineUnread is what to say when the offline hours cannot be moved because
// their file is damaged.
func offlineUnread(err error) (string, bool) {
	var damaged *api.DamagedFileError
	if !errors.As(err, &damaged) {
		return "", false
	}
	return fmt.Sprintf("Your offline hours could not be read: %s. The file was not changed.", damaged.Path), true
}

// moveAtStart is moveOfflineData at the start of the app: what moved, or the
// warning to show when the move failed.
func moveAtStart(c *api.Client) (notice, warning string) {
	n, err := moveOfflineData(c)
	if text, ok := offlineUnread(err); ok {
		return "", text
	}
	if err != nil {
		return "", fmt.Sprintf("Your offline hours are still on this computer, not in your account (%s). "+
			"tpom tries again when it starts.", strings.TrimSuffix(api.Reason(err), "."))
	}
	return n, ""
}

// checkForUpdate looks for a newer release in the background (at most once
// a day, silent on any error) and tells the running app about it.
func checkForUpdate(p *tea.Program) {
	if update.Disabled() || update.IsDev(appVersion) {
		return
	}
	go func() {
		if line := update.Banner(appVersion, update.Check(context.Background())); line != "" {
			p.Send(app.UpdateMsg(line))
		}
	}()
}

// runWelcome shows the welcome screen: sign in, create an account or use
// tpom offline, then the setup questions.
func runWelcome(fromOffline bool, greeting string) (welcome.Model, error) {
	w := welcome.New(welcomeDeps(), fromOffline)
	w.SetNotice(greeting)
	p := tea.NewProgram(w, tea.WithAltScreen())
	final, err := p.Run()
	if err != nil {
		return welcome.Model{}, err
	}
	return final.(welcome.Model), nil
}

// welcomeDeps connects the welcome screen to the account and the offline file.
func welcomeDeps() welcome.Deps {
	return welcome.Deps{
		NeverHadAccount: !api.HadAccount(),
		Login:           api.Login,
		Register:        api.Register,
		SignedIn: func(tok api.AuthToken) (welcome.Client, string, error) {
			if err := api.SaveAuth(tok); err != nil {
				return nil, "", fmt.Errorf("saving the sign-in: %w", err)
			}
			c, err := api.NewClient()
			if err != nil {
				return nil, "", err
			}
			notice := ""
			if api.HasOfflineData() {
				n, err := moveOfflineData(c)
				if text, ok := offlineUnread(err); ok {
					notice = text
				} else if err != nil {
					notice = "Your offline hours are still on this computer, not in your account: " + err.Error()
				} else {
					notice = n
				}
			}
			return c, notice, nil
		},
		Offline:     func() (welcome.Client, error) { return api.NewOfflineClient() },
		SignOut:     api.Logout,
		SendCode:    api.SendResetCode,
		CheckCode:   api.VerifyResetCode,
		SetPassword: api.SetResetPassword,
	}
}

// moveOfflineData adds what was studied offline on this computer to the
// signed-in account, and says what moved ("" for nothing).
func moveOfflineData(c *api.Client) (string, error) {
	// An offline run that tpom was closed during moves along.
	offline, err := api.NewMovingClient()
	if err != nil {
		return "", err
	}
	t := timer.New(offline)
	t.KeepRecovered()
	sum, err := c.UploadOffline()
	if err != nil {
		return "", err
	}
	var msg string
	switch sum.Sessions {
	case 0:
	case 1:
		msg = fmt.Sprintf("Your offline session (%s) is now in your account.", board.FormatHours(sum.Hours))
	default:
		msg = fmt.Sprintf("Your %d offline sessions (%s) are now in your account.", sum.Sessions, board.FormatHours(sum.Hours))
	}
	if sum.KeptGoal > 0 {
		msg = strings.TrimSpace(msg + " The account keeps its daily goal of " +
			board.FormatHours(float64(sum.KeptGoal)/60) + "; change it in Settings (p).")
	}
	return msg, nil
}

// reportOfflineMove moves offline data to the account just signed in to,
// after `tpom login` or `tpom register`, and says what happened.
func reportOfflineMove() {
	if !api.HasOfflineData() {
		return
	}
	c, err := api.NewClient()
	if err == nil {
		var n string
		if n, err = moveOfflineData(c); err == nil {
			if n != "" {
				fmt.Println(n)
			}
			return
		}
	}
	fmt.Printf("Your offline hours are still on this computer, not in your account (%v). tpom tries again when it starts.\n", err)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Execute runs the root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
