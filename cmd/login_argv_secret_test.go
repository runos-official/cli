package cmd

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

/*
FCR 1573. `runos login --api-key <credential>` and `runos login preauth --token <token>` put a
secret in argv, where shell history and the process list record it. A bare --api-key reads the
credential from RUNOS_API_KEY. A value in argv still works, so no script breaks, and the CLI warns.
*/
func TestResolveLoginAPIKey(t *testing.T) {
	for _, tc := range []struct {
		name      string
		flag      string
		args      []string
		env       string
		want      string
		wantArgv  bool
		wantError string
	}{
		{name: "no flag is the browser sign-in", want: ""},
		{name: "bare flag reads the environment", flag: loginAPIKeyFromEnv, env: "pat-from-env", want: "pat-from-env"},
		{name: "bare flag with an empty environment is refused", flag: loginAPIKeyFromEnv, wantError: "RUNOS_API_KEY"},
		{name: "a value after a space is in argv", flag: loginAPIKeyFromEnv, args: []string{"pat-in-argv"}, env: "pat-from-env", want: "pat-in-argv", wantArgv: true},
		{name: "a value after = is in argv", flag: "pat-in-argv", want: "pat-in-argv", wantArgv: true},
		{name: "two values are refused", flag: loginAPIKeyFromEnv, args: []string{"a", "b"}, wantError: "one credential"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "RUNOS_API_KEY" {
					return tc.env
				}
				return ""
			}
			got, inArgv, err := resolveLoginAPIKey(tc.flag, tc.args, getenv)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("want an error containing %q, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want || inArgv != tc.wantArgv {
				t.Errorf("got (%q, argv=%v), want (%q, argv=%v)", got, inArgv, tc.want, tc.wantArgv)
			}
		})
	}
}

// newAPIKeyLoginTestCommand builds a login command with the real --api-key flag, so the test
// covers how cobra parses it, not only the decision.
func newAPIKeyLoginTestCommand(socketPath string) (*cobra.Command, *bytes.Buffer) {
	command := &cobra.Command{Use: "login", RunE: runLogin, SilenceUsage: true, SilenceErrors: true}
	registerLoginAPIKeyFlag(command.Flags())
	command.Flags().String("account-id", "", "")
	command.Flags().Bool("no-browser", true, "")
	command.Flags().Bool("json", true, "")
	command.Flags().String("socket", socketPath, "")
	stderr := &bytes.Buffer{}
	command.SetOut(&bytes.Buffer{})
	command.SetErr(stderr)
	return command, stderr
}

func TestLoginAPIKeyReadsTheEnvironmentOrWarnsAboutArgv(t *testing.T) {
	for _, tc := range []struct {
		name     string
		argv     []string
		env      string
		want     string
		wantWarn bool
	}{
		{name: "bare flag, credential in the environment", argv: []string{"--api-key", "--account-id", "acct1"}, env: "pat-from-env", want: "pat-from-env"},
		{name: "bare flag last", argv: []string{"--account-id", "acct1", "--api-key"}, env: "pat-from-env", want: "pat-from-env"},
		{name: "documented space form still works", argv: []string{"--account-id", "acct1", "--api-key", "pat-in-argv"}, want: "pat-in-argv", wantWarn: true},
		{name: "space form before another flag", argv: []string{"--api-key", "pat-in-argv", "--account-id", "acct1"}, want: "pat-in-argv", wantWarn: true},
		{name: "equals form", argv: []string{"--api-key=pat-in-argv", "--account-id", "acct1"}, want: "pat-in-argv", wantWarn: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conductor := newFakeConductor(t)
			daemon := newFakeDaemon(t)
			writeConfig(t, conductor.server.URL, "aaaaa", false)
			t.Setenv("RUNOS_API_KEY", tc.env)

			command, stderr := newAPIKeyLoginTestCommand(daemon.path)
			command.SetArgs(tc.argv)
			captureStdout(t, func() {
				if err := command.Execute(); err != nil {
					t.Fatalf("login: %v\nstderr: %s", err, stderr)
				}
			})

			if got, _ := readConfig(t)["api_key"].(string); got != tc.want {
				t.Errorf("stored api_key = %q, want %q", got, tc.want)
			}
			warned := strings.Contains(stderr.String(), "command line")
			if warned != tc.wantWarn {
				t.Errorf("argv warning printed = %v, want %v; stderr: %q", warned, tc.wantWarn, stderr)
			}
			if tc.wantWarn && !strings.Contains(stderr.String(), "RUNOS_API_KEY") {
				t.Errorf("the warning must name the safe alternative, got %q", stderr)
			}
		})
	}
}

// The real root command must still route `login --api-key <value>` to login, not refuse the value
// as an unknown subcommand.
func TestRootRoutesTheSpaceFormToLogin(t *testing.T) {
	c, _, err := rootCmd.Find([]string{"login", "--api-key", "pat-in-argv", "--account-id", "acct1"})
	if err != nil || c != loginCmd {
		t.Fatalf("Find = %v, %v; want loginCmd", c, err)
	}
}

// The preauth token has no other source yet, so the command warns where the token went.
func TestPreauthWarnsThatTheTokenIsInArgv(t *testing.T) {
	conductor := profileConductor(t, http.StatusOK, `{"success":false,"error":"expired","message":"no"}`, "")
	writeConfig(t, conductor.URL, "aaaaa", false)

	command := &cobra.Command{Use: "preauth", RunE: runPreauth, SilenceUsage: true, SilenceErrors: true}
	command.Flags().String("token", "", "")
	command.Flags().String("device-id", "", "")
	stderr := &bytes.Buffer{}
	command.SetErr(stderr)
	command.SetArgs([]string{"--token", "device-token", "--device-id", "dev1"})
	_ = command.Execute()

	if !strings.Contains(stderr.String(), "command line") {
		t.Errorf("preauth must warn that --token is in argv, got %q", stderr)
	}
}
