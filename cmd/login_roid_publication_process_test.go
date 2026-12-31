package cmd

import (
	"bufio"
	"context"
	"encoding/json"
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
			var mu sync.Mutex
			var revoked []string
			nextDevice := 0
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.URL.Path {
				case "/device/authorize":
					nextDevice++
					code := fmt.Sprint(nextDevice)
					respondJSON(w, http.StatusOK, fmt.Sprintf(`{"device_code":%q,"user_code":%q,"expires_in":600,"interval":5}`, code, code))
				case "/device/token":
					if err := r.ParseForm(); err != nil {
						http.Error(w, "bad device poll", http.StatusBadRequest)
						return
					}
					code := r.Form.Get("device_code")
					refresh := newestToken
					if code == "1" {
						refresh = "first synthetic token"
					}
					respondJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"refresh_token":%q,"expires_in":600}`, code, refresh))
				case "/v1/me":
					person := originalPerson
					if !differentIssuer && r.Header.Get("Authorization") == "Bearer 1" {
						person = otherPerson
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
					revoked = append(revoked, in.Token)
					w.WriteHeader(http.StatusNoContent)
				case "/cli/token":
					var in struct {
						Refresh string `json:"refresh_token"`
					}
					if json.NewDecoder(r.Body).Decode(&in) != nil || in.Refresh != newestToken ||
						slices.Contains(revoked, newestToken) || r.Header.Get(roidauth.ProofHeader) == "" {
						http.Error(w, "replacement refresh refused", http.StatusBadRequest)
						return
					}
					respondJSON(w, http.StatusOK, `{"access_token":"synthetic fresh access","refresh_token":"synthetic successor","expires_in":600}`)
				default:
					http.NotFound(w, r)
				}
			})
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
			second := startRoidLoginProcess(t, ctx, oldIssuer.URL, false)
			second.expect(t, "approval")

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
			mu.Lock()
			onlyOriginal := len(revoked) > 0 && !slices.ContainsFunc(revoked, func(token string) bool { return token != originalToken })
			mu.Unlock()
			if !onlyOriginal {
				t.Error("the issuer must receive revocation only for the original family")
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
	cmd := &cobra.Command{}
	report := processLoginReporter{textSignIn{out: io.Discard}, bufio.NewScanner(os.Stdin), os.Args[4] == "true"}
	if err := roidLoginReporting(cmd, cfg, roidauth.Discovery{}, report, false, false, signInOptions{}); err != nil {
		t.Fatal(err)
	}
	fmt.Println("done")
}
