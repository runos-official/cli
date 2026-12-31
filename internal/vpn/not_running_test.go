package vpn

import (
	"errors"
	"strings"
	"testing"
)

/*
An installed service that does not answer is not a missing one.

After an update macOS killed the first new process of the service, and launchd started it again 20
seconds later. In between every command said "Run 'sudo runos vpn install' first": a needless install
for a service that was installed and came back by itself.
*/
func TestAnInstalledServiceThatDoesNotAnswerIsNotCalledMissing(t *testing.T) {
	dialErr := errors.New("connection refused")
	installed := notRunning(SocketPath, func() bool { return true }, dialErr)

	text := installed.Error()
	for _, want := range []string{"is installed", SocketPath, "runos vpn restart"} {
		if !strings.Contains(text, want) {
			t.Errorf("message must contain %q, got %q", want, text)
		}
	}
	// Desktop offers Install when it sees these words.
	if strings.Contains(text, "VPN service is not running (") {
		t.Errorf("Desktop would offer an install for an installed service: %q", text)
	}
	if !errors.Is(installed, dialErr) {
		t.Error("the reason of the failed connection is lost")
	}
}

func TestAMissingServiceNamesTheInstall(t *testing.T) {
	text := notRunning(SocketPath, func() bool { return false }, errors.New("no such file")).Error()
	if !strings.Contains(text, "service is not running ("+SocketPath+")") || !strings.Contains(text, "runos vpn install") {
		t.Errorf("a missing service must name the install, got %q", text)
	}
}

// The service of the machine says nothing about another socket (--socket), so it is not asked.
func TestTheServiceOfTheMachineIsNotAskedAboutAnotherSocket(t *testing.T) {
	err := notRunning("/tmp/other.sock", func() bool { t.Error("asked"); return true }, errors.New("no such file"))
	if err.Installed {
		t.Error("another socket is not the installed service")
	}
}

func TestTheReportNamesTheRestartForAnInstalledService(t *testing.T) {
	finding := func(installed bool) string {
		probe := SocketProbe{State: "not-running", Detail: SocketPath, Installed: installed}
		return strings.Join(findingsFor(ReportInput{Socket: probe, SignedIn: true}, nil), "\n")
	}
	if got := finding(true); !strings.Contains(got, "vpn restart") || strings.Contains(got, "vpn install") {
		t.Errorf("installed: %q", got)
	}
	if got := finding(false); !strings.Contains(got, "vpn install") {
		t.Errorf("missing: %q", got)
	}
}
