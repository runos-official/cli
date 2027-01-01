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
		finish: func(_ context.Context, complete func(func() error) error) error {
			if complete != nil {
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
