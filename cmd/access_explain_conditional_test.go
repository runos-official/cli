package cmd

import (
	"bytes"
	"strings"
	"testing"
)

// FCR 2515: the identity service answers deny with conditional when it had
// no source address or risk verdict. The text output showed that denial
// like a final one.
func TestExplainSaysThatADenialIsConditional(t *testing.T) {
	const note = "Certainty: conditional"
	for _, tc := range []struct {
		name, authoritativeness string
		want                    bool
	}{
		{"decided without all context", "conditional", true},
		{"decided with all context", "authoritative", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			renderExplainCredential(&out, explainCredentialResponse{
				Outcome: "deny", Authoritativeness: tc.authoritativeness, Conditions: []string{"reason:missing_context"},
			})
			if !strings.Contains(out.String(), "Decision: denied\n") {
				t.Errorf("the decision line changed:\n%s", out.String())
			}
			if got := strings.Contains(out.String(), note); got != tc.want {
				t.Errorf("%q shown = %v, want %v:\n%s", note, got, tc.want, out.String())
			}
		})
	}
}
