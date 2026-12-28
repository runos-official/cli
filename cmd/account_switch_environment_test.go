package cmd

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 3704: `runos login` refuses a profile whose API and Console belong to different environments.
// `runos account switch` and `account add` asked the one for a device code and sent the person to
// the other.
func TestAccountSwitchRefusesAMixedEnvironmentBeforeTheSignIn(t *testing.T) {
	for _, account := range []string{"bbbbb", ""} {
		isolateConfigEnv(t)
		cfg := &config.Config{ConductorURL: gateDevAPI, ConsoleURL: gatePresetCons}
		if err := cfg.Save(); err != nil {
			t.Fatal(err)
		}
		n := gateNetwork(t, nil)

		err := authenticateAndSwitchAccount(switchTestCommand(), account)

		if err == nil || !strings.Contains(err.Error(), gateDevAPI) || !strings.Contains(err.Error(), gatePresetCons) {
			t.Errorf("account %q: err = %v", account, err)
		}
		if n.count(gateIssuerHosts) != 0 || n.count(gateAuthHosts) != 0 {
			t.Errorf("account %q: a sign-in started: %v", account, n.paths)
		}
	}
}

// A switch that needs a browser signs in at the identity service that the profile names, as `runos
// login` does, and asks the API server for nothing.
func TestAccountSwitchSignsInAtTheIssuerOfTheProfile(t *testing.T) {
	signInWithTheBrowserAtOnce(t)
	for _, account := range []string{"bbbbb", ""} {
		isolateConfigEnv(t)
		if err := savePreset(t).Save(); err != nil {
			t.Fatal(err)
		}
		n := gateNetwork(t, nil)
		signInWithoutWaiting(t, gatePresetIss, gatePresetAPI)

		if err := authenticateAndSwitchAccount(switchTestCommand(), account); err == nil {
			t.Fatal("expected the stand-in to refuse the sign-in")
		}

		if !n.saw("id.example.com", "/device/authorize") {
			t.Errorf("account %q: the identity service was not asked for a code: %v", account, n.paths)
		}
		if n.count(gateAuthHosts) != 0 {
			t.Errorf("account %q: the API server was asked: %v", account, n.paths)
		}
	}
}
