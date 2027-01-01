package roidauth

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/config"
)

func TestLoginPublishesCredentialsWithTheRecordedGeneration(t *testing.T) {
	for _, test := range []struct {
		name        string
		publishFail bool
		reject      bool
	}{
		{name: "saved"},
		{name: "config publication failed", publishFail: true},
		{name: "approval refused", reject: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
			issuer := newFakeRoid(t)
			store := openTestEncryptedStore(t, filepath.Join(t.TempDir(), "credentials.enc"))
			old := newTestSession(t, issuer, store)
			id := login(t, issuer, old)
			oldSeed, err := store.Get(old.keyItem())
			if err != nil {
				t.Fatal(err)
			}
			oldRefresh, err := store.Get(old.refreshItem())
			if err != nil {
				t.Fatal(err)
			}
			oldGeneration := credentialGeneration(oldSeed)
			cfg := &config.Config{AuthIssuer: issuer.srv.URL}
			cfg.ApplyRoidLogin(cfg.AuthIssuer, id.PersonID, "acct1", "2026-01-01T00:00:00Z")
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}

			fail := errors.New("synthetic publication refusal")
			replacement := newTestSession(t, issuer, store)
			replacement.LockPath = old.LockPath
			var newGeneration string
			_, err = replacement.LoginAndPublish(context.Background(), nil, nil, func(_ context.Context, id Identity, previous, next string, write func() error) error {
				if test.reject {
					return fail
				}
				newGeneration = next
				if previous != oldGeneration || next == previous {
					t.Error("replacement did not identify both generations")
				}
				record := config.RoidSignIn{Issuer: cfg.AuthIssuer, PersonID: id.PersonID, Generation: next}
				return cfg.PublishRoidLogin(context.Background(), record, previous, "acct1", func() error {
					saved, err := config.LoadLocal()
					if err != nil {
						return err
					}
					if saved.Roid == nil || saved.Roid.Generation != oldGeneration {
						t.Error("the legacy record must be bound before credentials change")
					}
					if err := write(); err != nil {
						return err
					}
					if test.publishFail {
						return fail
					}
					return nil
				})
			})
			wantGeneration, wantRevocations := newGeneration, 0
			if test.publishFail || test.reject {
				wantRevocations = 1
				wantGeneration = oldGeneration
				if test.reject {
					wantGeneration = ""
				}
				if !errors.Is(err, fail) {
					t.Fatalf("LoginAndPublish returned %v, want publication refusal", err)
				}
				seed, keyErr := store.Get(old.keyItem())
				refresh, refreshErr := store.Get(old.refreshItem())
				if keyErr != nil || refreshErr != nil || !bytes.Equal(seed, oldSeed) || !bytes.Equal(refresh, oldRefresh) {
					t.Errorf("failed publication did not preserve the previous pair: %v", errors.Join(keyErr, refreshErr))
				}
			} else if err != nil {
				t.Fatal(err)
			} else if _, err := old.CaptureRetirement(context.Background(), oldGeneration, nil); err == nil {
				t.Error("retirement accepted a replacement pair for the old recorded generation")
			}

			saved, err := config.LoadLocal()
			if err != nil || saved.Roid == nil || saved.Roid.Generation != wantGeneration {
				t.Fatalf("saved config does not name the expected generation: %v", err)
			}
			reader := newTestSession(t, issuer, store)
			reader.Person, reader.LockPath = id.PersonID, old.LockPath
			if _, err := reader.Bearer(); err != nil {
				t.Fatalf("the recorded sign-in could not refresh: %v", err)
			}
			issuer.mu.Lock()
			defer issuer.mu.Unlock()
			if issuer.logouts != wantRevocations {
				t.Errorf("logout calls = %d, want %d", issuer.logouts, wantRevocations)
			}
		})
	}
}

func TestLoginKeepsTheSessionLockUntilTheRecordIsSaved(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	old := newTestSession(t, issuer, store)
	id := login(t, issuer, old)
	replacement := newTestSession(t, issuer, store)
	replacement.LockPath = old.LockPath
	written := make(chan string, 1)
	finishSave := make(chan struct{})
	var finishOnce sync.Once
	finish := func() { finishOnce.Do(func() { close(finishSave) }) }
	defer finish()
	loginDone := make(chan error, 1)
	go func() {
		_, err := replacement.LoginAndPublish(context.Background(), nil, nil, func(_ context.Context, _ Identity, previous, _ string, write func() error) error {
			if err := write(); err != nil {
				return err
			}
			written <- previous
			select {
			case <-finishSave:
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("test did not release config publication")
			}
		})
		loginDone <- err
	}()
	var previousGeneration string
	select {
	case previousGeneration = <-written:
	case err := <-loginDone:
		t.Fatalf("login ended before publication: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("login did not write its credential pair")
	}

	reader := newTestSession(t, issuer, store)
	reader.Person, reader.LockPath = id.PersonID, old.LockPath
	captureDone := make(chan error, 1)
	go func() {
		_, err := reader.CaptureRetirement(context.Background(), previousGeneration, nil)
		captureDone <- err
	}()
	select {
	case <-captureDone:
		t.Fatal("retirement read the credential slots before config publication finished")
	case <-time.After(50 * time.Millisecond):
	}
	finish()
	select {
	case err := <-loginDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("login did not finish config publication")
	}
	select {
	case err := <-captureDone:
		if err == nil {
			t.Error("retirement accepted the replacement for the previous generation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retirement remained blocked after config publication")
	}
}
