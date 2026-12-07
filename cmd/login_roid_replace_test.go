package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAFailedRevokeOnlyWarns(t *testing.T) {
	held := &heldSignIn{
		person: "p_alice",
		finish: func(_ context.Context, updateConfig func(bool) error) error {
			if updateConfig != nil {
				t.Error("replacement cleanup must not edit config")
			}
			return errors.New("server down")
		},
	}
	var warn bytes.Buffer
	held.retire(context.Background(), &warn)
	if !strings.Contains(warn.String(), "server down") {
		t.Fatalf("warning %q does not carry the reason", warn.String())
	}
}

func TestRetiringNothingIsSafe(t *testing.T) {
	var held *heldSignIn
	held.retire(context.Background(), &bytes.Buffer{})
}

func TestRoidReplacementChecksTheApprover(t *testing.T) {
	for _, test := range []struct {
		name, person  string
		held          *heldSignIn
		require, deny bool
	}{
		{name: "VPN rejects a different person", person: "p_bob", held: &heldSignIn{person: "p_alice"}, require: true, deny: true},
		{name: "VPN accepts the same person", person: "p_alice", held: &heldSignIn{person: "p_alice"}, require: true},
		{name: "ordinary login accepts a different person", person: "p_bob", held: &heldSignIn{person: "p_alice"}},
		{name: "VPN accepts a first sign-in", person: "p_bob", require: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkRoidApprover(test.held, test.person, test.require)
			if test.deny {
				if !errors.Is(err, errDifferentApprover) {
					t.Fatalf("approval returned %v, want different-person refusal", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
