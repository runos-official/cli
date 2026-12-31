package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/vpn"
	"github.com/runos-official/cli/version"
)

/*
`vpn restart` says success only when the restarted service answers.

It printed "RunOS VPN service restarted" as soon as the service manager took the order. On a Mac the
new process was killed at once and came back 20 seconds later, so the next command found no service.
These tests use a fake service and a socket of their own: none reaches the service of the machine.
*/

type fakeRestart struct {
	err  error
	then func()
}

func (f fakeRestart) Restart() error {
	if f.err == nil && f.then != nil {
		f.then()
	}
	return f.err
}

// serveStatusAt answers every request on a socket of the test with this response.
func serveStatusAt(t *testing.T, socket string, response vpn.Response) {
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Errorf("listen: %v", err)
		return
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = bufio.NewReader(conn).ReadBytes('\n')
			data, _ := json.Marshal(response)
			_, _ = conn.Write(append(data, '\n'))
			_ = conn.Close()
		}
	}()
}

func TestRestartFailsWhenTheServiceNeverAnswers(t *testing.T) {
	var out bytes.Buffer
	socket := shortTestSocket(t)
	err := restartVPNService(&out, fakeRestart{}, vpn.NewClient(socket), 300*time.Millisecond)
	if err == nil {
		t.Fatal("a service that never answers must make the restart fail")
	}
	for _, want := range []string{"did not come back", socket, "runos vpn status", "runos vpn logs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must contain %q, got %q", want, err)
		}
	}
	if strings.Contains(err.Error(), "vpn install") {
		t.Errorf("the service is installed, so the error must not name the install: %q", err)
	}
	assertPlainErrorText(t, "restart without an answer", err.Error())
	if out.Len() != 0 {
		t.Errorf("a failed restart must not print success: %q", out.String())
	}
}

func TestRestartWaitsForAServiceThatComesBackLater(t *testing.T) {
	var out bytes.Buffer
	socket := shortTestSocket(t)
	const away = 400 * time.Millisecond
	service := fakeRestart{then: func() {
		time.AfterFunc(away, func() {
			serveStatusAt(t, socket, vpn.Response{Status: &vpn.Status{Version: version.Version}})
		})
	}}
	begin := time.Now()
	if err := restartVPNService(&out, service, vpn.NewClient(socket), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(begin); took < away {
		t.Errorf("the restart reported success after %s, before the service answered", took)
	}
	if !strings.Contains(out.String(), "it now runs the current runos build") {
		t.Errorf("output = %q", out.String())
	}
}

// A service that is still restoring its session says so. It runs, so the restart worked.
func TestRestartAcceptsAServiceThatIsStillStarting(t *testing.T) {
	var out bytes.Buffer
	socket := shortTestSocket(t)
	serveStatusAt(t, socket, vpn.Response{Error: "the RunOS VPN service is still starting"})
	if err := restartVPNService(&out, fakeRestart{}, vpn.NewClient(socket), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "current runos build") || !strings.Contains(out.String(), "restarted; it is still starting") {
		t.Errorf("the build is not known, output = %q", out.String())
	}
}

func TestRestartNamesAnotherBuild(t *testing.T) {
	var out bytes.Buffer
	socket := shortTestSocket(t)
	serveStatusAt(t, socket, vpn.Response{Status: &vpn.Status{Version: "0.0.1-other"}})
	if err := restartVPNService(&out, fakeRestart{}, vpn.NewClient(socket), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "current runos build") || !strings.Contains(out.String(), "0.0.1-other") {
		t.Errorf("the service runs another build, output = %q", out.String())
	}
}

func TestRestartReportsTheServiceManager(t *testing.T) {
	var out bytes.Buffer
	refused := errors.New("launchctl says no")
	err := restartVPNService(&out, fakeRestart{err: refused}, vpn.NewClient(shortTestSocket(t)), time.Minute)
	if !errors.Is(err, refused) || out.Len() != 0 {
		t.Errorf("err = %v, output = %q", err, out.String())
	}
}
