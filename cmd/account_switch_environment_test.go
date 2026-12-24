package cmd

import (
	"errors"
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

// The browser sign-in of a switch does not use the issuer of the profile, so an issuer that the
// check of `runos login` refuses must not stop it.
func TestAccountSwitchStillSignsInWhenOnlyTheIssuerDiffers(t *testing.T) {
	const api, console, issuer = "https://api.one.example.test", "https://console.one.example.test", "https://auth.two.example.test"
	for name, tc := range map[string]struct {
		cfg             config.Config
		apiEnv, consEnv string
	}{
		"issuer of the preset, both URLs from the environment": {
			cfg:    config.Config{ConductorURL: "https://api.two.example.test", ConsoleURL: "https://console.two.example.test", AuthIssuer: issuer},
			apiEnv: api, consEnv: console},
		"remote issuer, API and Console on this machine": {
			cfg: config.Config{ConductorURL: "http://localhost:3000", ConsoleURL: "http://localhost:5173", AuthIssuer: issuer, AuthIssuerExplicit: true}},
		"all of one environment": {
			cfg: config.Config{ConductorURL: api, ConsoleURL: console, AuthIssuer: "https://auth.one.example.test"}},
		"custom API and Console on one domain, no issuer": {
			cfg: config.Config{ConductorURL: api, ConsoleURL: console}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RUNOS_API_KEY", "")
			t.Setenv("RUNOS_ACCOUNT_ID", "")
			t.Setenv("RUNOS_API_URL", tc.apiEnv)
			t.Setenv("CONSOLE_URL", tc.consEnv)
			if err := tc.cfg.Save(); err != nil {
				t.Fatal(err)
			}
			stop := errors.New("the sign-in started")
			previous := authenticateInBrowser
			authenticateInBrowser = func(*config.Config, io.Writer) (browserSession, error) { return browserSession{}, stop }
			t.Cleanup(func() { authenticateInBrowser = previous })

			accountSwitchCmd.SetOut(io.Discard)
			if err := authenticateAndSwitchAccount(accountSwitchCmd, ""); !errors.Is(err, stop) {
				t.Errorf("the switch did not reach the sign-in: %v", err)
			}
		})
	}
}
