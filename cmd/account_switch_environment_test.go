package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 3704: `runos login` refuses a profile whose API and Console belong to different environments.
// `runos account switch` and `account add` asked the one for a device code and sent the person to
// the other.
func TestAccountSwitchRefusesAMixedEnvironmentBeforeTheSignIn(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	for _, account := range []string{"bbbbb", ""} {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("RUNOS_API_KEY", "")
		t.Setenv("RUNOS_ACCOUNT_ID", "")
		t.Setenv("RUNOS_API_URL", "")
		t.Setenv("CONSOLE_URL", "")
		cfg := &config.Config{ConductorURL: "https://api.one.example.test", ConsoleURL: "https://console.two.example.test"}
		if err := cfg.Save(); err != nil {
			t.Fatal(err)
		}
		signIns := 0
		previous := authenticateInBrowser
		authenticateInBrowser = func(*config.Config, io.Writer) (browserSession, error) {
			signIns++
			return browserSession{AccountID: "bbbbb"}, nil
		}
		t.Cleanup(func() { authenticateInBrowser = previous })

		accountSwitchCmd.SetOut(io.Discard)
		err := authenticateAndSwitchAccount(accountSwitchCmd, account)
		if signIns != 0 {
			t.Errorf("account %q: a sign-in started", account)
		}
		if err == nil || !strings.Contains(err.Error(), "api.one.example.test") || !strings.Contains(err.Error(), "console.two.example.test") {
			t.Errorf("account %q: err = %v", account, err)
		}
	}
}
