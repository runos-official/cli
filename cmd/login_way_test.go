package cmd

import (
	"errors"
	"github.com/runos-official/cli/internal/roidapi"
	"io"
	"strings"
	"testing"
)

func TestChooseWay(t *testing.T) {
	for _, tc := range []struct {
		name, system, env           string
		noSignal, disabled, missing bool
		way                         signInWay
		open                        bool
	}{
		{"legacy", "linux", "SSH_TTY", true, false, true, wayCode, true},
		{"legacy disabled", "linux", "", true, true, false, wayCode, false},
		{"disabled", "darwin", "", false, true, false, wayCode, false},
		{"remote", "darwin", "SSH_CONNECTION", false, false, false, wayCode, false},
		{"remote terminal", "windows", "SSH_TTY", false, false, false, wayCode, false},
		{"no display", "linux", "", false, false, false, wayCode, false},
		{"no opener", "linux", "DISPLAY", false, false, true, wayCode, false},
		{"X", "linux", "DISPLAY", false, false, false, wayLocal, true},
		{"Wayland", "linux", "WAYLAND_DISPLAY", false, false, false, wayLocal, true},
		{"macOS", "darwin", "", false, false, false, wayLocal, true},
		{"Windows", "windows", "", false, false, false, wayLocal, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, open := chooseWay(wayOptions{signal: !tc.noSignal, noBrowser: tc.disabled, system: tc.system, opener: !tc.missing, env: func(key string) string {
				if key == tc.env {
					return "set"
				}
				return ""
			}})
			if got != tc.way || open != tc.open {
				t.Fatalf("got %v, %v", got, open)
			}
		})
	}
}

func TestAccessOpensConfirmation(t *testing.T) {
	old := launchBrowser
	defer func() { launchBrowser = old }()
	var opened string
	launchBrowser = func(address string) (<-chan error, error) { opened = address; return make(chan error), nil }
	const address = "https://console.example.com/confirm"
	stepUpPrompt(io.Discard, openBrowser)(&roidapi.StepUpRequiredError{URL: address})
	if opened != address {
		t.Errorf("opened %q", opened)
	}
}

func TestWatchBrowser(t *testing.T) {
	for _, tc := range []struct {
		name        string
		start, exit error
		late        bool
		want        string
	}{
		{"success", nil, nil, false, "true"},
		{"start", errors.New("start failed"), nil, false, "false"},
		{"quick", nil, errors.New("exit failed"), false, "false"},
		{"late", nil, errors.New("exit failed"), true, "true,false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exits := make(chan error, 1)
			if !tc.late {
				exits <- tc.exit
			}
			old := launchBrowser
			defer func() { launchBrowser = old }()
			launchBrowser = func(string) (<-chan error, error) { return exits, tc.start }
			var out strings.Builder
			watch := watchBrowser(&jsonSignIn{out: &out}, "https://console.example.com/device", wayCode)
			if tc.late {
				exits <- tc.exit
			}
			watch.stop()
			var got []string
			for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				if strings.Contains(line, `"browserOpened":true`) {
					got = append(got, "true")
				} else if strings.Contains(line, `"browserOpened":false`) {
					got = append(got, "false")
				}
			}
			if strings.Join(got, ",") != tc.want {
				t.Fatalf("events: %s", out.String())
			}
		})
	}
}
