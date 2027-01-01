package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

func TestReplacementLoginPreservesNewestSignInAcrossProcesses(t *testing.T) {
	for _, differentIssuer := range []bool{false, true} {
		name := "different person"
		if differentIssuer {
			name = "different issuer"
		}
		t.Run(name, func(t *testing.T) {
			isolateConfigEnv(t)
			t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
			t.Setenv(auth.PassphraseEnvVar, "synthetic replacement test passphrase")
			const originalPerson, otherPerson = "p_original", "p_other"
			const originalToken, newestToken = "original synthetic token", "newest synthetic token"
			fake := &replacementIssuer{firstPerson: originalPerson, person: originalPerson, newest: newestToken}
			if !differentIssuer {
				fake.firstPerson = otherPerson
			}
			handler := http.HandlerFunc(fake.serve)
			oldIssuer := httptest.NewServer(handler)
			t.Cleanup(oldIssuer.Close)
			firstIssuer := oldIssuer
			if differentIssuer {
				firstIssuer = httptest.NewServer(handler)
				t.Cleanup(firstIssuer.Close)
			}
			cfg := &config.Config{AuthIssuer: firstIssuer.URL, ConductorURL: firstIssuer.URL}
			cfg.ApplyRoidLogin(oldIssuer.URL, originalPerson, "acct-example", "2026-01-01T00:00:00Z")
			cfg.DefaultClusterID = "initial-cluster"
			storeRoidTestPair(t, oldIssuer.URL, originalPerson, originalToken)
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			first := startRoidLoginProcess(t, ctx, firstIssuer.URL, true)
			first.expect(t, "approval")

			const savedCluster = "savedcluster"
			if err := runConfigSet(&cobra.Command{}, []string{"cid", savedCluster}); err != nil {
				t.Fatal(err)
			}
			first.advance(t)
			first.expect(t, "saved")
			if _, err := cfg.UpdateLocal(func(c *config.Config) bool {
				if c.DefaultClusterID != savedCluster {
					t.Error("sign-in reverted an unrelated setting saved during approval")
				}
				c.AuthIssuer, c.ConductorURL = oldIssuer.URL, oldIssuer.URL
				return true
			}); err != nil {
				t.Fatal(err)
			}
			// The second sign-in starts from the record of the first one, and ends before the first
			// one ends the sign-in that it replaced.
			second := startRoidLoginProcess(t, ctx, oldIssuer.URL, false)
			second.expect(t, "approval")
			second.advance(t)
			second.expect(t, "done")
			second.wait(t)
			newest, err := config.LoadLocal()
			if err != nil || newest.Roid == nil || newest.Roid.Generation == "" {
				t.Fatalf("newest record is missing: %v", err)
			}

			first.advance(t)
			first.expect(t, "done")
			first.wait(t)
			saved, err := config.LoadLocal()
			if err != nil || !newest.MatchesRoidSignIn(saved) {
				t.Fatalf("the completed cleanup changed the newest config: %v", err)
			}
			if saved.DefaultClusterID != savedCluster {
				t.Error("the completed sign-ins lost the saved default cluster")
			}
			// The second sign-in ended the first one, and the first one ended the original one.
			if got := fake.revocations(); !slices.Contains(got, originalToken) || slices.Contains(got, newestToken) {
				t.Errorf("revoked %v, want the original family and never the newest one", got)
			}
			reader, err := auth.RoidSession(saved)
			if err != nil {
				t.Fatal(err)
			}
			if access, err := reader.Bearer(); err != nil || access != "synthetic fresh access" {
				t.Fatalf("the newest sign-in did not refresh: %v", err)
			}
		})
	}
}

// replacementIssuer is the identity service of the process tests. The sign-in with the first device
// code gets the person firstPerson and the refresh token "first synthetic token"; a later one gets
// person and newest.
type replacementIssuer struct {
	firstPerson, person, newest string

	mu      sync.Mutex
	devices int
	revoked []string
}

func (f *replacementIssuer) revocations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.revoked)
}

func (f *replacementIssuer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/device/authorize":
		f.devices++
		code := fmt.Sprint(f.devices)
		respondJSON(w, http.StatusOK, fmt.Sprintf(`{"device_code":%q,"user_code":%q,"expires_in":600,"interval":5}`, code, code))
	case "/device/token":
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad device poll", http.StatusBadRequest)
			return
		}
		code := r.Form.Get("device_code")
		refresh := f.newest
		if code == "1" {
			refresh = "first synthetic token"
		}
		respondJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"refresh_token":%q,"expires_in":600}`, code, refresh))
	case "/v1/me":
		person := f.person
		if r.Header.Get("Authorization") == "Bearer 1" {
			person = f.firstPerson
		}
		respondJSON(w, http.StatusOK, fmt.Sprintf(`{"person_id":%q}`, person))
	case "/user/accounts":
		respondJSON(w, http.StatusOK, `{"accounts":[{"aid":"acct-example"}]}`)
	case "/cli/logout":
		var in struct{ Token string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad logout", http.StatusBadRequest)
			return
		}
		f.revoked = append(f.revoked, in.Token)
		w.WriteHeader(http.StatusNoContent)
	case "/cli/token":
		var in struct {
			Refresh string `json:"refresh_token"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Refresh != f.newest ||
			slices.Contains(f.revoked, f.newest) || r.Header.Get(roidauth.ProofHeader) == "" {
			http.Error(w, "replacement refresh refused", http.StatusBadRequest)
			return
		}
		respondJSON(w, http.StatusOK, `{"access_token":"synthetic fresh access","refresh_token":"synthetic successor","expires_in":600}`)
	default:
		http.NotFound(w, r)
	}
}

// While one sign-in waits for its approval, another command changes the sign-in. The one that
// waited is refused, its credential is ended, and what the other command did stays.
func TestASignInThatChangedDuringTheWaitIsNotOverwritten(t *testing.T) {
	const originalPerson, originalToken = "p_original", "original synthetic token"
	for _, test := range []struct {
		name, person string
		logout       bool
	}{
		{name: "another person", person: "p_other"},
		{name: "the same person", person: originalPerson},
		{name: "a logout", logout: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateConfigEnv(t)
			t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
			t.Setenv(auth.PassphraseEnvVar, "synthetic replacement test passphrase")
			fake := &replacementIssuer{firstPerson: originalPerson, person: test.person, newest: "newest synthetic token"}
			issuer := httptest.NewServer(http.HandlerFunc(fake.serve))
			t.Cleanup(issuer.Close)
			cfg := &config.Config{AuthIssuer: issuer.URL, ConductorURL: issuer.URL}
			cfg.ApplyRoidLogin(issuer.URL, originalPerson, "acct-example", "2026-01-01T00:00:00Z")
			storeRoidTestPair(t, issuer.URL, originalPerson, originalToken)
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			waiting := startRoidLoginProcess(t, ctx, issuer.URL, false)
			waiting.expect(t, "approval")
			if test.logout {
				daemon := newFakeDaemon(t)
				command := &cobra.Command{}
				command.Flags().String("socket", daemon.path, "")
				if err := runLogout(command, nil); err != nil {
					t.Fatal(err)
				}
			} else {
				other := startRoidLoginProcess(t, ctx, issuer.URL, false)
				other.expect(t, "approval")
				other.advance(t)
				other.expect(t, "done")
				other.wait(t)
			}
			changed, err := config.LoadLocal()
			if err != nil {
				t.Fatal(err)
			}

			waiting.advance(t)
			waiting.expect(t, "failed sign_in_changed")
			waiting.expect(t, "refused")
			waiting.wait(t)

			saved, err := config.LoadLocal()
			if err != nil || !changed.MatchesRoidSignIn(saved) {
				t.Fatalf("the sign-in that waited changed the saved record: %v", err)
			}
			// The first device code is the one of the sign-in that waited.
			if got := fake.revocations(); !slices.Contains(got, "first synthetic token") || slices.Contains(got, fake.newest) {
				t.Errorf("revoked %v, want the sign-in that waited and not the newest one", got)
			}
			if test.logout {
				if saved.Roid != nil {
					t.Errorf("the refused sign-in undid the logout: %+v", saved.Roid)
				}
				return
			}
			reader, err := auth.RoidSession(saved)
			if err != nil {
				t.Fatal(err)
			}
			if access, err := reader.Bearer(); err != nil || access == "" {
				t.Fatalf("the sign-in of the other command does not work: %v", err)
			}
		})
	}
}

type roidLoginProcess struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Scanner
	stderr *strings.Builder
}

func startRoidLoginProcess(t *testing.T, ctx context.Context, issuer string, pause bool) *roidLoginProcess {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestRoidLoginProcess$", "--", issuer, fmt.Sprint(pause))
	cmd.Env = append(os.Environ(), "RUNOS_TEST_ROID_LOGIN_PROCESS=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return &roidLoginProcess{cmd: cmd, input: input, output: bufio.NewScanner(output), stderr: &stderr}
}

func (p *roidLoginProcess) expect(t *testing.T, want string) {
	t.Helper()
	if !p.output.Scan() || p.output.Text() != want {
		t.Errorf("login process printed %q, want %q", p.output.Text(), want)
		p.wait(t)
		t.FailNow()
	}
}

func (p *roidLoginProcess) advance(t *testing.T) {
	t.Helper()
	if _, err := fmt.Fprintln(p.input, "advance"); err != nil {
		t.Fatal(err)
	}
}

func (p *roidLoginProcess) wait(t *testing.T) {
	t.Helper()
	for p.output.Scan() {
		t.Log(p.output.Text())
	}
	if err := p.cmd.Wait(); err != nil {
		t.Fatalf("login process failed: %v\n%s", err, p.stderr)
	}
}

type processLoginReporter struct {
	textSignIn
	input *bufio.Scanner
	pause bool
}

func (r processLoginReporter) DeviceCode(_, _ string) {
	fmt.Println("approval")
	r.input.Scan()
}

func (r processLoginReporter) Failed(reason, _ string) { fmt.Println("failed", reason) }

func (r processLoginReporter) Authorized() {
	if r.pause {
		fmt.Println("saved")
		r.input.Scan()
	}
}

func TestRoidLoginProcess(t *testing.T) {
	if os.Getenv("RUNOS_TEST_ROID_LOGIN_PROCESS") != "1" {
		return
	}
	if len(os.Args) != 5 || os.Args[2] != "--" {
		t.Fatal("missing login process arguments")
	}
	cfg, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AuthIssuer, cfg.ConductorURL = os.Args[3], os.Args[3]
	fresh := cfg.Clone()
	fresh.Roid = nil
	session, err := auth.RoidSession(&fresh)
	if err != nil {
		t.Fatal(err)
	}
	session.Client.Sleep = func(time.Duration) {}
	// A person at a terminal says Yes when another person approved. The subject of these tests is
	// what happens to two sign-ins at once, not the question.
	stdinIsTerminal = func() bool { return true }
	stdinInForeground = func() bool { return true }
	yes := newLineReader(strings.NewReader("y\n"), func() {})
	terminalLines = func() *lineReader { return yes }
	cmd := &cobra.Command{}
	report := processLoginReporter{textSignIn{out: io.Discard}, bufio.NewScanner(os.Stdin), os.Args[4] == "true"}
	switch err := roidLoginReporting(cmd, cfg, roidauth.Discovery{}, report, false, false, signInOptions{}); {
	case errors.Is(err, config.ErrSignInChanged):
		fmt.Println("refused")
	case err != nil:
		t.Fatal(err)
	default:
		fmt.Println("done")
	}
}
