package dynacmd

import (
	"strings"
	"testing"
)

// An agent shows the person the address and the code, and says to type the code on the page. It
// asks for no comparison: an address can hold no code, so there is nothing to compare.
func TestTheRecoveryStepsSayToTypeTheCode(t *testing.T) {
	steps := strings.Join(sessionExpiredRecovery(), "\n")
	for _, want := range []string{"runos login --no-browser --json", "`deviceId`", "`url`", "type", "approve only"} {
		if !strings.Contains(steps, want) {
			t.Errorf("the steps do not say %q:\n%s", want, steps)
		}
	}
	for _, never := range []string{"match", "compare", "check it"} {
		if strings.Contains(strings.ToLower(steps), never) {
			t.Errorf("the steps ask for a comparison (%q):\n%s", never, steps)
		}
	}
}
