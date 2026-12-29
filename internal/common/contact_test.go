package common

import (
	"strings"
	"testing"
)

// Someone locked out of their account is told to write to Contact, so a release
// must not go out with the placeholder.
func TestContactIsKnown(t *testing.T) {
	if strings.Contains(Contact, "OWNER:") {
		t.Errorf("Contact is still the placeholder %q: put the address in messages.go", Contact)
	}
}
