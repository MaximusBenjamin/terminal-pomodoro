package timer

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// idleScript asks CoreGraphics for the seconds since the last hardware input
// event of any type. Reading it needs no permission.
const idleScript = `ObjC.bindFunction("CGEventSourceSecondsSinceLastEventType", ["double", ["int", "unsigned int"]]); $.CGEventSourceSecondsSinceLastEventType(1, 0xFFFFFFFF)`

// systemIdle returns how long there has been no key press or mouse move.
func systemIdle() (time.Duration, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", idleScript).Output()
	if err != nil {
		return 0, false
	}
	s, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || s < 0 {
		return 0, false
	}
	return time.Duration(s * float64(time.Second)), true
}
