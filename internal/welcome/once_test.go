package welcome

import (
	"strings"
	"testing"
)

// "Account created for" is said once: by the setup questions when they are
// asked, and by the app only when they are not.
func TestAccountCreatedIsSaidOnce(t *testing.T) {
	const said = "Account created for new@tpom.test."
	for _, asked := range []bool{true, false} {
		w := newWorld()
		w.account.profile.SetupDone = !asked
		m := keys(New(w.deps(), false), "c")
		m = keys(typeText(m, "new@tpom.test"), "enter")
		m = keys(typeText(m, "rightpass"), "enter")
		m = keys(typeText(m, "rightpass"), "enter")
		if asked {
			if !strings.Contains(m.View(), said) {
				t.Fatalf("setup does not say it:\n%s", m.View())
			}
			m = keys(typeText(m, "Nina"), "enter")
			m = keys(typeText(m, "maths"), "enter")
			for i := 0; i < 3 && m.outcome != Ready; i++ {
				m = keys(m, "enter")
			}
		}
		if m.outcome != Ready {
			t.Fatalf("asked %v: outcome %d:\n%s", asked, m.outcome, m.View())
		}
		if got := strings.Contains(m.Notice(), said); got == asked {
			t.Errorf("asked %v: the app is told %q", asked, m.Notice())
		}
	}
}
