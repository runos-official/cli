package cmd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
)

func TestRoidStatusUsesTheConfiguredProfileAuthority(t *testing.T) {
	for _, route := range []string{"direct Conductor", "Rapi fronted"} {
		t.Run(route, func(t *testing.T) {
			fronted := route == "Rapi fronted"
			var refreshes, wrongRoute atomic.Int32
			var revoked atomic.Bool
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !fronted && serveStatusIdentity(w, r) {
					return
				}
				switch r.URL.Path {
				case "/device/authorize":
					respondJSON(w, http.StatusOK, `{"device_code":"synthetic-device","user_code":"TEST","expires_in":600}`)
				case "/device/token":
					respondJSON(w, http.StatusOK, `{"access_token":"at_fixture","refresh_token":"rt_fixture","expires_in":600}`)
				case "/cli/token":
					refreshes.Add(1)
					respondJSON(w, http.StatusOK, `{"access_token":"at_fixture","refresh_token":"rt_fixture","expires_in":600}`)
				case "/cli/logout":
					var request struct{ Token string }
					if json.NewDecoder(r.Body).Decode(&request) != nil || request.Token != "rt_fixture" {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					revoked.Store(true)
					w.WriteHeader(http.StatusNoContent)
				default:
					wrongRoute.Add(1)
					http.NotFound(w, r)
				}
			}))
			defer issuer.Close()

			var response atomic.Int32
			response.Store(http.StatusOK)
			conductor := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/aaaaa/account/profile":
					switch code := int(response.Load()); code {
					case http.StatusOK:
						w.Header().Set(api.SessionExpiresHeader, "2030-01-01T00:00:00Z")
						respondJSON(w, code, `{"companyName":"Fixture"}`)
					case http.StatusUpgradeRequired:
						respondJSON(w, code, gateBody)
					default:
						w.WriteHeader(code)
					}
				case "/aaaaa/clusters":
					respondJSON(w, http.StatusOK, `{"clusters":[{"cid":"c1","name":"Fixture cluster"}]}`)
				default:
					http.NotFound(w, r)
				}
			})
			var backend http.Handler = conductor
			if fronted {
				server := httptest.NewServer(conductor)
				defer server.Close()
				upstream, err := url.Parse(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				backend = httputil.NewSingleHostReverseProxy(upstream)
			}

			var mu sync.Mutex
			proofs := map[string]bool{}
			profileReads := 0
			apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fronted && serveStatusIdentity(w, r) {
					return
				}
				if !fronted && (r.URL.Path == "/v1/me" || r.URL.Path == "/user/accounts") {
					http.NotFound(w, r)
					return
				}
				if r.URL.Path != "/aaaaa/account/profile" && r.URL.Path != "/aaaaa/clusters" {
					wrongRoute.Add(1)
					http.NotFound(w, r)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == "/aaaaa/account/profile" {
					profileReads++
				}
				id := statusProofID(r)
				if r.Header.Get("Authorization") != "Bearer at_fixture" || id == "" || proofs[id] {
					t.Error("request did not carry the expected token and a fresh request-bound proof")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				proofs[id] = true
				switch {
				case revoked.Load() || response.Load() == http.StatusUnauthorized:
					if fronted {
						respondJSON(w, http.StatusUnauthorized, `{"error":{"code":"rapi.unauthenticated","reason":"credential"}}`)
					} else {
						respondJSON(w, http.StatusUnauthorized, `{"error":"Invalid token"}`)
					}
				case response.Load() == http.StatusServiceUnavailable && fronted:
					respondJSON(w, http.StatusServiceUnavailable, `{"error":{"code":"rapi.identity_unavailable","reason":"introspection_unreachable"}}`)
				case response.Load() == http.StatusServiceUnavailable:
					respondJSON(w, http.StatusServiceUnavailable, `{"error":"Could not reach the identity service. Try again.","code":"auth.identity_unavailable"}`)
				default:
					backend.ServeHTTP(w, r)
				}
			}))
			defer apiServer.Close()

			writeConfig(t, apiServer.URL, "aaaaa", false)
			t.Setenv(auth.PassphraseEnvVar, "synthetic status passphrase")
			prepareRoidStore(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.AuthIssuer = issuer.URL
			session, err := auth.RoidSession(cfg)
			if err != nil {
				t.Fatal(err)
			}
			session.Client.Sleep = func(time.Duration) {}
			id, err := session.Login(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			cfg.ApplyRoidLogin(issuer.URL, id.PersonID, "aaaaa", "")
			cfg.DefaultClusterID = "c1"
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}

			cases := []struct {
				name          string
				code          int
				authenticated bool
			}{
				{"accepted", http.StatusOK, true},
				{"rejected proof", http.StatusUnauthorized, false},
				{"empty accepted response", http.StatusNoContent, true},
				{"route missing", http.StatusNotFound, true},
				{"authority unavailable", http.StatusServiceUnavailable, true},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					response.Store(int32(tc.code))
					status := statusJSON(t)
					if status["authenticated"] != tc.authenticated {
						t.Errorf("authenticated = %v, want %v", status["authenticated"], tc.authenticated)
					}
					if tc.code == http.StatusOK && (status["companyName"] != "Fixture" || status["sessionExpiresAt"] != "2030-01-01T00:00:00Z" || status["defaultClusterName"] != "Fixture cluster") {
						t.Error("status lost the profile, session-expiry header, or default cluster")
					}
					if tc.code == http.StatusUnauthorized {
						assertRoidStatusRefusal(t, status)
					}
				})
			}

			response.Store(http.StatusUpgradeRequired)
			var runErr error
			output := captureStdout(t, func() {
				_, runErr, _, _ = runLikeExecute(t, statusCommand(), "status", "--json", "--socket", "/nonexistent/runos-test.sock")
			})
			var gate *api.UpdateRequiredError
			if !errors.As(runErr, &gate) || !strings.Contains(output, api.UpdateRequiredCode) || strings.Contains(output, "authenticated") {
				t.Fatalf("profile version gate returned %v, %q", runErr, output)
			}

			response.Store(http.StatusOK)
			if err := session.Client.Logout("rt_fixture"); err != nil || !revoked.Load() {
				t.Fatalf("fixture did not confirm family revocation: %v", err)
			}
			assertRoidStatusRefusal(t, statusJSON(t))

			apiServer.Close()
			if status := statusJSON(t); status["authenticated"] != true || status["authError"] != nil {
				t.Error("a transport failure changed the locally recorded sign-in verdict")
			}
			if refreshes.Load() != 0 || wrongRoute.Load() != 0 {
				t.Errorf("warm status sent %d refreshes and %d unexpected route requests", refreshes.Load(), wrongRoute.Load())
			}
			mu.Lock()
			defer mu.Unlock()
			if profileReads != len(cases)+2 {
				t.Errorf("profile requests = %d, want one per completed poll and gate check", profileReads)
			}
		})
	}
}

func serveStatusIdentity(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/v1/me":
		respondJSON(w, http.StatusOK, `{"person_id":"p_fixture"}`)
	case "/user/accounts":
		respondJSON(w, http.StatusOK, `{"accounts":["aaaaa"]}`)
	default:
		return false
	}
	return true
}

func statusProofID(r *http.Request) string {
	var proof struct{ ID, Method, Target, Purpose string }
	raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get(roidauth.ProofHeader))
	if err != nil || json.Unmarshal(raw, &proof) != nil || proof.Purpose != "access" ||
		proof.Method != http.MethodGet || r.Method != http.MethodGet ||
		proof.Target != "http://"+r.Host+r.URL.Path {
		return ""
	}
	return proof.ID
}

func assertRoidStatusRefusal(t *testing.T, status map[string]any) {
	t.Helper()
	message, _ := status["authError"].(string)
	if status["authenticated"] != false || !strings.Contains(message, "runos login") || status["sessionExpired"] != nil {
		t.Error("status did not report the refusal of the cached sign-in")
	}
}
