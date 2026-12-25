//go:build !windows

package api

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// listSeparator is what Excel on this computer expects between the values of a
// CSV file. On a Mac that is a semicolon where numbers are written with a
// decimal comma, as in Dutch. Elsewhere there is no Excel: a comma.
func listSeparator() rune {
	if runtime.GOOS != "darwin" {
		return ','
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e",
		`ObjC.import("Foundation"); $.NSLocale.currentLocale.decimalSeparator.js`).Output()
	if err == nil && strings.TrimSpace(string(out)) == "," {
		return ';'
	}
	return ','
}
