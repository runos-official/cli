package cmd

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/roidauth"
)

/*
FCR160. A ten second timeout against the sign-in service is not a sign-out.

`runos status` had one bucket for "there is no new token", so a slow network reported the person as
not authenticated and put the raw Go error, request URL included, straight into the RunOS Desktop
menu bar. A caller branches on the KIND and a person reads the SENTENCE, so both are pinned here.
*/
func TestAFailedTokenRequestHasAKindAndASentence(t *testing.T) {
	timeout := &url.Error{
		Op: "Post", URL: "https://id.example.com/cli/token",
		Err: errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)"),
	}
	noHost := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("no such host")}
	for _, tc := range []struct {
		name        string
		err         error
		wantKind    any
		wantMessage []string
		notMessage  []string
		wantDetail  bool
	}{
		{"a timeout", fmt.Errorf("request failed: %w", timeout), authErrorNetwork,
			[]string{"reach", "unaffected"}, []string{"id.example.com", "deadline", "runos login"}, true},
		{"a host that does not resolve", fmt.Errorf("request failed: %w", noHost), authErrorNetwork,
			[]string{"reach", "unaffected"}, []string{"no such host", "runos login"}, true},
		{"the sign-in ended", fmt.Errorf("%w: %w", auth.ErrNotAuthenticated, roidauth.ErrSessionEnded), authErrorRejected,
			[]string{"runos login"}, nil, false},
		{"a refusal of the service that ends no sign-in claims no kind", &roidauth.Error{Status: 403, Code: "authz.needs"}, nil,
			[]string{"authz.needs"}, nil, false},
		{"any other failure claims no kind", errors.New("could not open the credential store"), nil,
			[]string{"credential store"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := map[string]any{}

			applyAuthError(status, tc.err)

			if status["authErrorKind"] != tc.wantKind {
				t.Errorf("kind = %v, want %v", status["authErrorKind"], tc.wantKind)
			}
			message, _ := status["authError"].(string)
			for _, want := range tc.wantMessage {
				if !strings.Contains(message, want) {
					t.Errorf("message %q must contain %q", message, want)
				}
			}
			for _, unwanted := range tc.notMessage {
				if strings.Contains(message, unwanted) {
					t.Errorf("message %q must NOT contain %q", message, unwanted)
				}
			}
			if _, present := status["authErrorDetail"]; present != tc.wantDetail {
				t.Errorf("a detail for a bug report: %v, want %v", present, tc.wantDetail)
			}
		})
	}
}
