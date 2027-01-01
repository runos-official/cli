package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// stubIssuerCheck replaces the discovery check and counts its calls.
func stubIssuerCheck(t *testing.T, err error) *int {
	t.Helper()
	calls := 0
	previous := checkRoidIssuer
	checkRoidIssuer = func(string) (roidauth.Discovery, error) { calls++; return roidauth.Discovery{}, err }
	t.Cleanup(func() { checkRoidIssuer = previous })
	return &calls
}

const gateTestIssuer = "https://id.example.com"

// A profile that names no issuer has no way to sign in. The person learns what to do, and nobody is
// asked.
func TestASignInWithoutAnIssuerIsRefused(t *testing.T) {
	calls := stubIssuerCheck(t, errors.New("must not be called"))
	var stdout bytes.Buffer

	_, err := checkSignInService(&config.Config{}, &jsonSignIn{out: &stdout})

	if !errors.Is(err, errNoSignInService) || !strings.Contains(err.Error(), "runos config set auth-issuer <issuer-url>") {
		t.Fatalf("err = %v, want a refusal that names the fix", err)
	}
	if *calls != 0 {
		t.Fatalf("%d checks for a profile with no issuer", *calls)
	}
	if !strings.Contains(stdout.String(), `"reason":"identity_service_unknown"`) {
		t.Fatalf("the JSON stream %q carries no error event", stdout.String())
	}
}

func TestASignInStartsWhenTheIssuerAnswers(t *testing.T) {
	calls := stubIssuerCheck(t, nil)
	if _, err := checkSignInService(&config.Config{AuthIssuer: gateTestIssuer}, textSignIn{out: io.Discard}); err != nil {
		t.Fatalf("a live issuer refused the sign-in: %v", err)
	}
	if *calls != 1 {
		t.Fatalf("%d checks, want 1", *calls)
	}
}

// Every failure stops the sign-in. The error names the issuer and says how to go on, and a caller
// that reads the JSON stream gets an error event with the same sentence. No text offers another way
// to sign in, because there is none.
func TestASignInFailsClosedOnEveryFailureOfTheIssuer(t *testing.T) {
	for name, cause := range map[string]error{
		"not deployed": errors.New(gateTestIssuer + " answered HTTP 404 for its discovery document"),
		"timeout":      errors.New("could not reach " + gateTestIssuer + ": context deadline exceeded"),
		"reset":        errors.New("could not reach " + gateTestIssuer + ": connection reset by peer"),
		"5xx":          errors.New(gateTestIssuer + " answered HTTP 503 for its discovery document"),
		"tls":          errors.New("could not reach " + gateTestIssuer + ": tls: failed to verify certificate"),
		"bad body":     errors.New(gateTestIssuer + " did not answer a discovery document: invalid character"),
		"wrong id":     errors.New("the discovery document at " + gateTestIssuer + " names issuer \"x\""),
	} {
		t.Run(name, func(t *testing.T) {
			stubIssuerCheck(t, cause)
			var stdout bytes.Buffer
			_, err := checkSignInService(&config.Config{AuthIssuer: gateTestIssuer}, &jsonSignIn{out: &stdout})
			if !errors.Is(err, cause) {
				t.Fatalf("err = %v, want the cause in it", err)
			}
			if !strings.Contains(err.Error(), "Try again later") || strings.Contains(err.Error(), "config set auth-issuer") {
				t.Fatalf("error %q must say to try again, and offer no other sign-in", err)
			}
			var event map[string]any
			if jerr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &event); jerr != nil {
				t.Fatalf("stdout %q is not one JSON event: %v", stdout.String(), jerr)
			}
			if event["event"] != "error" || event["reason"] != "identity_service_unavailable" || !strings.Contains(fmt.Sprint(event["message"]), gateTestIssuer) {
				t.Fatalf("event = %v", event)
			}
		})
	}
}

// An established sign-in is checked too, because the answer decides which address the person gets.
// A failed check changes nothing in the recorded sign-in.
func TestAnEstablishedSignInIsCheckedToo(t *testing.T) {
	for _, recorded := range []string{gateTestIssuer, "https://ID.example.com/"} {
		calls := stubIssuerCheck(t, errors.New("unreachable"))
		cfg := &config.Config{AuthIssuer: gateTestIssuer, Roid: &config.RoidSignIn{Issuer: recorded, PersonID: "p_alice"}}
		if _, err := checkSignInService(cfg, textSignIn{out: io.Discard}); err == nil || *calls != 1 {
			t.Fatalf("recorded %s: err=%v checks=%d", recorded, err, *calls)
		}
		if cfg.Roid == nil || cfg.Roid.PersonID != "p_alice" {
			t.Fatalf("recorded %s: the sign-in changed: %+v", recorded, cfg.Roid)
		}
	}
}

// A sign-in made against another issuer is checked at the issuer of the profile.
func TestASignInMadeAtAnotherIssuerIsChecked(t *testing.T) {
	calls := stubIssuerCheck(t, errors.New("unreachable"))
	cfg := &config.Config{AuthIssuer: gateTestIssuer, Roid: &config.RoidSignIn{Issuer: "https://other.example.com", PersonID: "p_alice"}}
	if _, err := checkSignInService(cfg, textSignIn{out: io.Discard}); err == nil || *calls != 1 {
		t.Fatalf("a sign-in for another issuer counted as established (err=%v checks=%d)", err, *calls)
	}
}

// The check is bounded: a dead issuer costs a sign-in five seconds and no more. The default
// check hands that bound to roidauth.CheckIssuer, so this fails if either side changes it.
func TestTheIssuerCheckIsBoundedByFiveSeconds(t *testing.T) {
	var got time.Duration
	previous := discoverIssuer
	discoverIssuer = func(_ string, timeout time.Duration) (roidauth.Discovery, error) {
		got = timeout
		return roidauth.Discovery{}, nil
	}
	t.Cleanup(func() { discoverIssuer = previous })
	if _, err := checkRoidIssuer("https://id.example.com"); err != nil {
		t.Fatal(err)
	}
	if got != 5*time.Second {
		t.Fatalf("the discovery check runs with a %s timeout, want 5s", got)
	}
}

// loginWiring runs the real `runos login` entry point against a stand-in issuer that answers every
// request with `answer`, and a stand-in conductor that a sign-in must never ask. It returns the paths
// each side saw and the error.
func loginWiring(t *testing.T, answer http.HandlerFunc, report signInReporter) (issuerPaths, conductorPaths []string, err error) {
	t.Helper()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuerPaths = append(issuerPaths, r.URL.Path)
		answer(w, r)
	}))
	t.Cleanup(issuer.Close)
	conductor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conductorPaths = append(conductorPaths, r.URL.Path)
		http.Error(w, "stop here", http.StatusServiceUnavailable)
	}))
	t.Cleanup(conductor.Close)

	cfg := membershipTestConfig(t, conductor.URL)
	cfg.AuthIssuer = issuer.URL
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	prepareRoidStore(t)
	c := &cobra.Command{}
	c.SetErr(io.Discard)
	err = interactiveLoginReporting(c, report, false, false)
	return issuerPaths, conductorPaths, err
}

// The wiring for a failure: the login fails, names the issuer, and asks nobody else. A 404 used to
// send the person to another sign-in.
func TestLoginAgainstAnIssuerThatFailsAsksNobodyElse(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var stdout bytes.Buffer
			issuerPaths, conductorPaths, err := loginWiring(t, func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "no", status)
			}, &jsonSignIn{out: &stdout})
			if err == nil {
				t.Fatal("login succeeded against a failing issuer")
			}
			for _, want := range []string{fmt.Sprint(status), "Try again later"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not say %q", err, want)
				}
			}
			if len(conductorPaths) != 0 {
				t.Fatalf("the API server was asked %v after the identity service failed", conductorPaths)
			}
			if len(issuerPaths) != 1 || issuerPaths[0] != roidauth.DiscoveryPath {
				t.Fatalf("the issuer was asked %v; only the discovery document may be requested", issuerPaths)
			}
			if !strings.Contains(stdout.String(), `"reason":"identity_service_unavailable"`) {
				t.Fatalf("the JSON stream %q carries no error event for RunOS Desktop", stdout.String())
			}
		})
	}
}

// The wiring for the happy path: an issuer that serves a valid discovery document gets the
// device sign-in (its authorize endpoint is called), and the API server is not asked.
func TestLoginAgainstALiveIssuerStartsTheDeviceSignIn(t *testing.T) {
	t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "test-only-passphrase")
	issuerPaths, conductorPaths, err := loginWiring(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == roidauth.DiscoveryPath {
			base := "http://" + r.Host
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": base, "device_authorization_endpoint": base + "/device/authorize"})
			return
		}
		http.Error(w, "stop here", http.StatusServiceUnavailable)
	}, &jsonSignIn{out: io.Discard})
	if err == nil {
		t.Fatal("expected the stand-in to stop the sign-in")
	}
	if len(conductorPaths) != 0 {
		t.Fatalf("the API server was asked %v", conductorPaths)
	}
	if len(issuerPaths) < 2 || issuerPaths[0] != roidauth.DiscoveryPath || issuerPaths[1] != "/device/authorize" {
		t.Fatalf("the issuer saw %v; want the discovery document, then the device authorize call", issuerPaths)
	}
}
