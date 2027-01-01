package localsignin

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// otherProgramEnv holds "<network> <options> <address>" for the second program.
const otherProgramEnv = "RUNOS_TEST_OTHER_PROGRAM"

// otherStatus is the answer of the second program to every request. The listener never gives it.
const otherStatus = http.StatusTeapot

// TestOtherProgram is no test: it is the second program, which startOtherProgram starts. It listens
// on every address of the computer and ends when its input closes.
func TestOtherProgram(t *testing.T) {
	setup := strings.Fields(os.Getenv(otherProgramEnv))
	if len(setup) != 3 {
		t.Skip("only a part of other tests")
	}
	config := net.ListenConfig{}
	if setup[1] == "shared" {
		config.Control = shared
	}
	ln, err := config.Listen(context.Background(), setup[0], setup[2])
	if err != nil {
		fmt.Printf("refused %v\n", err)
		return
	}
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(otherStatus) }))
	}()
	fmt.Printf("listens %s\n", ln.Addr())
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// startOtherProgram returns the port of the second program, or "" when the system refused the bind.
func startOtherProgram(t *testing.T, network, options, address string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	program := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOtherProgram$")
	program.Env = append(os.Environ(), otherProgramEnv+"="+network+" "+options+" "+address)
	input, err := program.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := program.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		input.Close()
		_ = program.Wait()
		cancel()
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatalf("the second program said %q: %v", line, err)
	}
	word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	switch word {
	case "listens":
		return rest[strings.LastIndex(rest, ":")+1:]
	case "refused":
		t.Logf("%s refuses the bind of %s: %s", runtime.GOOS, address, rest)
		return ""
	}
	t.Fatalf("the second program said %q", line)
	return ""
}

var wildcards = []struct{ name, network, options, address string }{
	{"every IPv4 address", "tcp4", "plain", "0.0.0.0:"},
	{"every IPv4 address, shared", "tcp4", "shared", "0.0.0.0:"},
	{"every address", "tcp", "plain", "[::]:"},
	{"every address, shared", "tcp", "shared", "[::]:"},
}

// connections is how many connections one test makes to the address of the listener.
const connections = 20

// Windows and macOS let a second program listen on every address of the computer, on the port of the
// listener. Linux refuses that. The answer of the browser must reach the listener on all of them.
func TestTheAnswerReachesTheListenerBesideAWildcard(t *testing.T) {
	for _, tt := range wildcards {
		t.Run(tt.name, func(t *testing.T) {
			l, attempt := open(t, quick)
			port := l.host[strings.LastIndex(l.host, ":")+1:]
			beside := startOtherProgram(t, tt.network, tt.options, tt.address+port) != ""
			if beside && runtime.GOOS == "linux" {
				t.Error("the system accepted the second bind")
			}
			for i := range connections {
				if res, _ := send(t, l, "GET", "/", l.host); res.StatusCode != http.StatusNotFound {
					t.Fatalf("connection %d: status %d, want %d", i+1, res.StatusCode, http.StatusNotFound)
				}
			}
			if res, _ := send(t, l, "GET", good(attempt, answerCode), l.host); res.StatusCode != http.StatusSeeOther {
				t.Fatalf("the answer got status %d, want %d", res.StatusCode, http.StatusSeeOther)
			}
			if answer := waitFor(t, l); answer.Denied || answer.Code.Reveal() != answerCode {
				t.Fatal("Wait did not give the answer")
			}
			if !beside {
				return
			}
			// The second program did listen all the time: without the listener it gets the connection.
			l.Close()
			if res, _ := send(t, l, "GET", "/", l.host); res.StatusCode != otherStatus {
				t.Errorf("after the close: status %d, want %d", res.StatusCode, otherStatus)
			}
			t.Logf("%s: %d connections beside %s", runtime.GOOS, connections+1, tt.address+port)
		})
	}
}

// The same with a second program that was there first. Listen takes a free port, so the test binds the
// port itself, with the options of the listener.
func TestAWildcardThatWasFirstGetsNoConnection(t *testing.T) {
	for _, tt := range wildcards {
		t.Run(tt.name, func(t *testing.T) {
			port := startOtherProgram(t, tt.network, tt.options, tt.address+"0")
			if port == "" {
				t.Fatal("the second program got no free port")
			}
			at := &Listener{host: "127.0.0.1:" + port}
			if res, _ := send(t, at, "GET", "/", at.host); res.StatusCode != otherStatus {
				t.Fatalf("before the bind: status %d, want %d", res.StatusCode, otherStatus)
			}
			config := net.ListenConfig{Control: exclusive}
			ln, err := config.Listen(context.Background(), "tcp4", at.host)
			if err != nil {
				t.Logf("%s refuses the bind of %s: %v", runtime.GOOS, at.host, err)
				return
			}
			srv := &http.Server{Handler: http.NotFoundHandler()}
			t.Cleanup(func() { srv.Close() })
			go func() { _ = srv.Serve(ln) }()
			for i := range connections {
				if res, _ := send(t, at, "GET", "/", at.host); res.StatusCode != http.StatusNotFound {
					t.Fatalf("connection %d: status %d, want %d", i+1, res.StatusCode, http.StatusNotFound)
				}
			}
			t.Logf("%s: %d connections beside %s", runtime.GOOS, connections, tt.address+port)
		})
	}
}
