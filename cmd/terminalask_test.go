//go:build darwin

package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/sys/unix"
)

// openPty is a new terminal: the side that reads and answers, and the side a
// program runs on.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	name := make([]byte, 128)
	for _, call := range []struct{ req, arg uintptr }{
		{unix.TIOCPTYGRANT, 0}, {unix.TIOCPTYUNLK, 0}, {unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))},
	} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), call.req, call.arg); e != 0 {
			t.Fatal(e)
		}
	}
	slave, err = os.OpenFile(string(name[:bytes.IndexByte(name, 0)]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return master, slave
}

// Each question for the background costs 5 seconds on a silent terminal, so
// starting asks once, and what comes after goes by that answer or non-answer.
func TestTheTerminalIsAskedForItsBackgroundOnce(t *testing.T) {
	if os.Getenv("TPOM_ASK_CHILD") != "" {
		stats.ReadTerminal()
		fmt.Printf("dark=%v\n", lipgloss.HasDarkBackground())
		return
	}
	for name, c := range map[string]struct{ answer, dark string }{
		"no answer": {"", "dark=true"},
		"light":     {"\x1b]11;rgb:ffff/ffff/ffff\x07", "dark=false"},
	} {
		master, slave := openPty(t)
		child := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		child.Env = append(os.Environ(), "TPOM_ASK_CHILD=1", "TERM=xterm-256color", "CI=", "COLORFGBG=")
		child.Stdin, child.Stdout, child.Stderr = slave, slave, slave
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		slave.Close()
		var out []byte
		buf, cursor := make([]byte, 4096), 0
		for {
			n, err := master.Read(buf)
			out = append(out, buf[:n]...)
			// The cursor question follows each colour question.
			for ; cursor < strings.Count(string(out), "\x1b[6n"); cursor++ {
				reply := "\x1b[1;1R"
				if bytes.HasSuffix(out, []byte("\x1b]11;?\x1b\\\x1b[6n")) {
					reply = c.answer + reply
				}
				master.WriteString(reply)
			}
			if err != nil {
				break
			}
		}
		if err := child.Wait(); err != nil {
			t.Fatalf("%s: %v\n%q", name, err, out)
		}
		master.Close()
		if asked := strings.Count(string(out), "\x1b]11;?"); asked != 1 || !strings.Contains(string(out), c.dark) {
			t.Errorf("%s: asked %d times, want once and %s: %q", name, asked, c.dark, out)
		}
	}
}
