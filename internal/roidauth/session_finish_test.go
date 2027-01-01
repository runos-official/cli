package roidauth

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// answerPath makes the fake answer one path with body, in place of the service.
func answerPath(f *fakeRoid, path string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != path {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
		return true
	}
}

// revocations returns the number of logout calls that the fake got.
func revocations(f *fakeRoid) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logouts
}

// A credential that roid issued and the CLI cannot keep must not stay live.
func TestASignInThatFailsAfterIssueRevokesTheCredential(t *testing.T) {
	for _, test := range []struct {
		name    string
		arrange func(f *fakeRoid)
	}{
		{name: "no refresh token", arrange: func(f *fakeRoid) {
			answerPath(f, "/device/token", http.StatusOK, `{"access_token":"at_example","expires_in":600}`)
		}},
		{name: "no access token", arrange: func(f *fakeRoid) {
			answerPath(f, "/device/token", http.StatusOK, `{"refresh_token":"rt_example","expires_in":600}`)
		}},
		{name: "a token answer with a field of the wrong type", arrange: func(f *fakeRoid) {
			answerPath(f, "/device/token", http.StatusOK, `{"access_token":"at_example","refresh_token":"rt_example","expires_in":"600"}`)
		}},
		{name: "identity read", arrange: func(f *fakeRoid) { answerPath(f, "/v1/me", http.StatusInternalServerError, `{}`) }},
		{name: "accounts read", arrange: func(f *fakeRoid) { answerPath(f, "/user/accounts", http.StatusInternalServerError, `{}`) }},
		{name: "bad person id", arrange: func(f *fakeRoid) { f.person = "not a person id" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeRoid(t)
			store := newMemStore()
			s := newTestSession(t, f, store)
			f.approve()
			test.arrange(f)

			if _, err := s.Login(context.Background(), nil); err == nil {
				t.Fatal("the sign-in succeeded")
			}
			if got := revocations(f); got != 1 {
				t.Errorf("logout calls = %d, want 1", got)
			}
			if len(store.items) != 0 {
				t.Errorf("the store holds %d items after a failed sign-in", len(store.items))
			}
		})
	}
}

// replacement is a second sign-in that got its credential, on a machine that holds a first one.
type replacement struct {
	f      *fakeRoid
	store  *memStore
	old    *Session
	next   *Session
	tokens Tokens
	key    *Key
	cfg    *config.Config
	cancel context.CancelFunc
	ctx    context.Context
}

func newReplacement(t *testing.T) *replacement {
	t.Helper()
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	r := &replacement{f: newFakeRoid(t), store: newMemStore()}
	r.old = newTestSession(t, r.f, r.store)
	id := login(t, r.f, r.old)
	r.cfg = &config.Config{AuthIssuer: r.f.srv.URL}
	r.cfg.ApplyRoidLogin(r.cfg.AuthIssuer, id.PersonID, "acct1", "2026-01-01T00:00:00Z")
	seed, err := r.store.Get(r.old.itemBaseFor(id.PersonID) + ".key")
	if err != nil {
		t.Fatal(err)
	}
	r.cfg.Roid.Generation = credentialGeneration(seed)
	if err := r.cfg.Save(); err != nil {
		t.Fatal(err)
	}
	r.next = newTestSession(t, r.f, r.store)
	r.next.LockPath = r.old.LockPath
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	start, err := r.next.Client.StartDevice(key)
	if err != nil {
		t.Fatal(err)
	}
	r.f.approve()
	r.key = key
	if r.tokens, err = r.next.Client.PollDevice(context.Background(), start, key, nil); err != nil {
		t.Fatal(err)
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	t.Cleanup(r.cancel)
	return r
}

// publish saves the record as the sign-in command does. during runs after the credentials are
// written and before the record is saved.
func (r *replacement) publish(during func() error) LoginPublisher {
	return func(ctx context.Context, id Identity, previous, next string, write func() error) error {
		record := config.RoidSignIn{Issuer: r.cfg.AuthIssuer, PersonID: id.PersonID, Generation: next}
		return r.cfg.PublishRoidLogin(ctx, record, previous, "acct1", func() error {
			if err := write(); err != nil {
				return err
			}
			if during != nil {
				return during()
			}
			return nil
		})
	}
}

// requireOnlyTheNewCredentialRevoked checks that the sign-in of before is the one that still works.
func (r *replacement) requireOnlyTheNewCredentialRevoked(t *testing.T) {
	t.Helper()
	r.f.mu.Lock()
	logouts, family := r.f.logouts, r.f.refresh[r.tokens.RefreshToken]
	revoked := r.f.revoked[family]
	r.f.mu.Unlock()
	if logouts != 1 || !revoked {
		t.Errorf("logout calls = %d, new family revoked = %t, want the new family alone", logouts, revoked)
	}
	reader := newTestSession(t, r.f, r.store)
	reader.Person, reader.LockPath = r.old.Person, filepath.Join(t.TempDir(), "roid.lock")
	// Without the cached access token the reader renews, which needs the refresh token and its key.
	if err := r.store.Delete(reader.accessItem()); err != nil && !errors.Is(err, securestore.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := reader.Identity(); err != nil {
		t.Errorf("the sign-in of before does not work: %v", err)
	}
}

// failingStore fails one operation on the items with one suffix.
type failingStore struct {
	securestore.Store
	operation, suffix string
	failure           error
	done              bool
}

func (s *failingStore) Get(item string) ([]byte, error) {
	if s.operation == "get" && strings.HasSuffix(item, s.suffix) {
		return nil, s.failure
	}
	return s.Store.Get(item)
}

// Set fails once, so that the restore of the sign-in of before can write.
func (s *failingStore) Set(item string, secret []byte) error {
	if s.operation == "set" && !s.done && strings.HasSuffix(item, s.suffix) {
		s.done = true
		return s.failure
	}
	return s.Store.Set(item, secret)
}

// directoryAt puts a folder where the CLI expects a file.
func directoryAt(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func configFile(t *testing.T, name string) string {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

func holdLock(t *testing.T, path string) {
	t.Helper()
	release, err := filelock.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
}

// Each exit of the finish path after the identity read revokes the new credential and leaves the
// sign-in of before as it was.
func TestEveryExitOfFinishLoginRevokesTheNewCredential(t *testing.T) {
	refusal := errors.New("synthetic refusal")
	for _, test := range []struct {
		name string
		// arrange breaks one step and returns the two arguments of FinishLogin that it needs.
		arrange func(t *testing.T, r *replacement) (Accept, LoginPublisher)
		want    error
		text    string
	}{
		{name: "refused by accept", want: refusal, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			return func(context.Context, Identity) error { return refusal }, r.publish(nil)
		}},
		{name: "session lock", arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.next.LockPath = t.TempDir()
			return nil, r.publish(nil)
		}},
		{name: "store read of the refresh token", want: refusal, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.next.Store = &failingStore{Store: r.store, operation: "get", suffix: ".refresh", failure: refusal}
			return nil, r.publish(nil)
		}},
		{name: "store read of the key", want: refusal, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.next.Store = &failingStore{Store: r.store, operation: "get", suffix: ".key", failure: refusal}
			return nil, r.publish(nil)
		}},
		{name: "store write of the key", want: refusal, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.next.Store = &failingStore{Store: r.store, operation: "set", suffix: ".key", failure: refusal}
			return nil, r.publish(nil)
		}},
		{name: "store write of the refresh token", want: refusal, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.next.Store = &failingStore{Store: r.store, operation: "set", suffix: ".refresh", failure: refusal}
			return nil, r.publish(nil)
		}},
		{name: "config lock", arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			directoryAt(t, configFile(t, "config.json.lock"))
			return nil, r.publish(nil)
		}},
		{name: "config read", arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			directoryAt(t, configFile(t, "config.json"))
			return nil, r.publish(nil)
		}},
		{name: "issuer changed", text: "issuer changed", arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			other := r.cfg.Clone()
			other.AuthIssuer = "https://id.example.com"
			if err := other.Save(); err != nil {
				t.Fatal(err)
			}
			return nil, r.publish(nil)
		}},
		{name: "sign-in changed", want: config.ErrSignInChanged, arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			other := r.cfg.Clone()
			other.ClearSession()
			if err := other.Save(); err != nil {
				t.Fatal(err)
			}
			return nil, r.publish(nil)
		}},
		{name: "config save", arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			path := configFile(t, "config.json")
			return nil, r.publish(func() error {
				directoryAt(t, path)
				return nil
			})
		}},
		{name: "stopped during accept", want: ErrSignInInterrupted, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			return func(context.Context, Identity) error { r.cancel(); return nil }, r.publish(nil)
		}},
		{name: "stopped during the identity read", want: ErrSignInInterrupted, arrange: func(_ *testing.T, r *replacement) (Accept, LoginPublisher) {
			r.f.mu.Lock()
			defer r.f.mu.Unlock()
			r.f.intercept = func(_ http.ResponseWriter, req *http.Request) bool {
				if req.URL.Path != "/v1/me" || req.Header.Get("Authorization") != "Bearer "+r.tokens.AccessToken {
					return false
				}
				r.cancel()
				select {
				case <-req.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return true
			}
			return nil, r.publish(nil)
		}},
		{name: "stopped while it waits for the session lock", want: ErrSignInInterrupted, arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			holdLock(t, r.next.LockPath)
			return func(context.Context, Identity) error { time.AfterFunc(20*time.Millisecond, r.cancel); return nil }, r.publish(nil)
		}},
		{name: "stopped while it waits for the config lock", want: ErrSignInInterrupted, arrange: func(t *testing.T, r *replacement) (Accept, LoginPublisher) {
			holdLock(t, configFile(t, "config.json.lock"))
			return func(context.Context, Identity) error { time.AfterFunc(20*time.Millisecond, r.cancel); return nil }, r.publish(nil)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newReplacement(t)
			accept, publish := test.arrange(t, r)

			_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, accept, publish)

			if err == nil || test.want != nil && !errors.Is(err, test.want) || !strings.Contains(err.Error(), test.text) {
				t.Fatalf("FinishLogin returned %v", err)
			}
			if r.next.Person != "" {
				t.Errorf("the failed session signs in as %q", r.next.Person)
			}
			r.requireOnlyTheNewCredentialRevoked(t)
		})
	}
}

func TestFinishLoginPublishesAndRevokesNothing(t *testing.T) {
	r := newReplacement(t)
	id, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, nil, r.publish(nil))
	if err != nil || id.PersonID != "p_alice" || r.next.Person != id.PersonID || revocations(r.f) != 0 {
		t.Fatalf("FinishLogin returned %+v, %v after %d logout calls", id, err, revocations(r.f))
	}
}

func TestAnAnswerWithNoTokenAtAllIsAnError(t *testing.T) {
	f := newFakeRoid(t)
	s := newTestSession(t, f, newMemStore())
	answerPath(f, "/device/token", http.StatusOK, `{"expires_in":600}`)
	if _, err := s.Login(context.Background(), nil); err == nil || revocations(f) != 0 {
		t.Fatalf("Login returned %v after %d logout calls", err, revocations(f))
	}
}

// A revocation that fails is one more sentence on the line of the reason, and no part of it passes
// for the reason.
func TestAFailedRevocationDoesNotReplaceTheReason(t *testing.T) {
	r := newReplacement(t)
	refusal := errors.New("synthetic refusal.")
	answerPath(r.f, "/cli/logout", http.StatusServiceUnavailable, `{"error":"temporarily_unavailable","error_description":"synthetic description"}`)

	_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, func(context.Context, Identity) error { return refusal }, nil)

	const want = "synthetic refusal. The new sign-in could not be revoked: the identity service answered temporarily_unavailable"
	var unrevoked *UnrevokedError
	var service *Error
	if err == nil || err.Error() != want || !errors.Is(err, refusal) || !errors.As(err, &unrevoked) || errors.As(err, &service) {
		t.Fatalf("FinishLogin returned %q, want %q with the refusal as its cause", err, want)
	}
}

const secondProcessVariable = "RUNOS_TEST_SECOND_PROCESS"

// accept waits for a person, so it holds no lock that another CLI process needs.
func TestAnotherProcessWorksWhileAcceptWaits(t *testing.T) {
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	f := newFakeRoid(t)
	dir := t.TempDir()
	path, lock := filepath.Join(dir, "creds.enc"), filepath.Join(dir, "roid.lock")
	old := newTestSession(t, f, openTestEncryptedStore(t, path))
	old.LockPath = lock
	id := login(t, f, old)
	cfg := &config.Config{AuthIssuer: f.srv.URL}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	next := newTestSession(t, f, openTestEncryptedStore(t, path))
	next.LockPath = lock
	f.approve()

	waited := errors.New("the second process did its work")
	_, err := next.LoginAndPublish(context.Background(), nil, func(ctx context.Context, _ Identity) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		second := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSecondProcess$")
		second.Env = append(os.Environ(), secondProcessVariable+"="+strings.Join([]string{f.srv.URL, path, lock, id.PersonID}, "\n"))
		if out, err := second.CombinedOutput(); err != nil {
			t.Errorf("the second process could not work: %v\n%s", err, out)
		}
		return waited
	}, nil)

	if !errors.Is(err, waited) {
		t.Fatalf("LoginAndPublish returned %v", err)
	}
}

// TestSecondProcess is the other CLI process of TestAnotherProcessWorksWhileAcceptWaits. It takes
// the session lock to read the sign-in, and the config lock to change a setting.
func TestSecondProcess(t *testing.T) {
	arguments := strings.Split(os.Getenv(secondProcessVariable), "\n")
	if len(arguments) != 4 {
		return
	}
	issuer, path, lock, person := arguments[0], arguments[1], arguments[2], arguments[3]
	session := &Session{Issuer: issuer, Person: person, Client: NewClient(issuer), LockPath: lock,
		Store: openTestEncryptedStore(t, path)}
	if _, err := session.Bearer(); err != nil {
		t.Fatal(err)
	}
	if _, err := (&config.Config{}).UpdateLocal(func(c *config.Config) bool {
		c.DefaultClusterID = "savedcluster"
		return true
	}); err != nil {
		t.Fatal(err)
	}
}
