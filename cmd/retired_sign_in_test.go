package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/cobra"
)

// The sentence for a person whose profile holds a sign-in of an earlier version.
const signInAgainSentence = "Run runos login to sign in again."

// writeRetiredProfile puts a profile on disk as an earlier version left it: signed in, with a session
// that this version can not use. issuer is empty for a profile that names no identity service.
func writeRetiredProfile(t *testing.T, apiURL, issuer string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"RUNOS_API_KEY", "RUNOS_ACCOUNT_ID", "RUNOS_API_URL", "CONSOLE_URL"} {
		t.Setenv(name, "")
	}
	data, err := json.Marshal(map[string]any{
		"env": "custom", "conductor_url": apiURL, "console_url": apiURL, "auth_issuer": issuer,
		"account_id": "aaaaa", "refresh_token": "old-session-value",
		"firebase": map[string]string{"api_key": "old-public-value", "auth_domain": "example.invalid", "project_id": "example"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".runos"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// countingServer answers every request with status and counts them.
func countingServer(t *testing.T, status int) (string, *atomic.Int32) {
	t.Helper()
	requests := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		respondJSON(w, status, `{}`)
	}))
	t.Cleanup(server.Close)
	return server.URL, requests
}

func TestStatusTellsAProfileOfAnEarlierVersionToSignInAgain(t *testing.T) {
	api, requests := countingServer(t, http.StatusOK)
	writeRetiredProfile(t, api, "")

	status := statusJSON(t)

	if status["authenticated"] != false || status["authErrorKind"] != "rejected" || status["authError"] != signInAgainSentence {
		t.Errorf("authenticated = %v, kind = %v, error = %v", status["authenticated"], status["authErrorKind"], status["authError"])
	}
	if out := statusText(t); !strings.Contains(out, signInAgainSentence) {
		t.Errorf("the text output does not say what to do:\n%s", out)
	}
	if requests.Load() != 0 {
		t.Error("the old session was used")
	}
}

func TestWhoamiTellsAProfileOfAnEarlierVersionToSignInAgain(t *testing.T) {
	api, requests := countingServer(t, http.StatusOK)
	writeRetiredProfile(t, api, "")
	cmd := &cobra.Command{}
	cmd.Flags().Bool("json", false, "")

	err := runWhoami(cmd, nil)

	if err == nil || !strings.Contains(err.Error(), signInAgainSentence) {
		t.Errorf("err = %v", err)
	}
	if requests.Load() != 0 {
		t.Error("the old session was used")
	}
}

// A sign-in goes to the identity service or nowhere. The API server has no part in it, not even when
// the identity service is missing or the profile names none.
func TestASignInNeverGoesThroughTheAPIServer(t *testing.T) {
	missing, _ := countingServer(t, http.StatusNotFound)
	for name, issuer := range map[string]string{"the identity service answers 404": missing, "the profile names no identity service": ""} {
		t.Run(name, func(t *testing.T) {
			api, requests := countingServer(t, http.StatusServiceUnavailable)
			writeRetiredProfile(t, api, issuer)
			cmd := &cobra.Command{}
			cmd.SetErr(io.Discard)

			err := interactiveLoginReporting(cmd, &jsonSignIn{out: io.Discard}, false, false)

			if err == nil {
				t.Error("the sign-in succeeded")
			}
			if requests.Load() != 0 {
				t.Errorf("the API server got %d requests of a sign-in", requests.Load())
			}
		})
	}
}
