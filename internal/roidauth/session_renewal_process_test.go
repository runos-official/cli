package roidauth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

func TestConcurrentProcessesRenewOneRoidFamily(t *testing.T) {
	for _, tc := range []struct {
		name         string
		lifetime     int
		delayedItem  string
		observe      string
		otherMapping bool
		expire       bool
		failReceipt  bool
		rotations    int
	}{
		{name: "25-second successor", lifetime: 25, delayedItem: "refresh", observe: "live", rotations: 1},
		{name: "600-second successor across mappings", lifetime: 600, delayedItem: "refresh", observe: "live", otherMapping: true, rotations: 1},
		{name: "31-second successor delayed by refresh save", lifetime: 31, delayedItem: "refresh", observe: "live", rotations: 1},
		{name: "31-second successor observed during access publication", lifetime: 31, delayedItem: "access", observe: "live", rotations: 1},
		{name: "31-second successor observed after access publication", lifetime: 31, delayedItem: "access", observe: "released", rotations: 1},
		{name: "completion write fails after access commit", lifetime: 31, delayedItem: "access", observe: "released", failReceipt: true, rotations: 1},
		{name: "past the margin before a new wave", lifetime: 31, delayedItem: "access", observe: "new", rotations: 2},
		{name: "expired while waiting", lifetime: 31, delayedItem: "access", observe: "released", expire: true, rotations: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issuer := newFakeRoid(t)
			issuer.accessTTL = int(accessSkew / time.Second)
			waiterAPI := issuer.srv.URL
			if tc.otherMapping {
				issuer.allowBothIdentityOrigins = true
				issuer.splitAPIHost()
				waiterAPI = issuer.api.URL
			}
			dir := t.TempDir()
			session := newTestSession(t, issuer, openTestEncryptedStore(t, filepath.Join(dir, "creds.enc")))
			session.LockPath = filepath.Join(dir, "roid.lock")
			issued := time.Now().Truncate(time.Second)
			session.Client.Now = func() time.Time { return issued }
			person := login(t, issuer, session).PersonID
			if tc.failReceipt {
				if err := os.Mkdir(session.accessCompletionPath(), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			issuer.mu.Lock()
			issuer.accessTTL = tc.lifetime
			issuer.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			const firstRoute = "/v1/me"
			const secondRoute = "/user/accounts"
			publisher := startRoidProcess(t, ctx, "TestRenewalProcess", dir, issuer.srv.URL, issuer.srv.URL, person,
				firstRoute, tc.delayedItem, issued.Format(time.RFC3339Nano), "false")
			waiter := startRoidProcess(t, ctx, "TestRenewalProcess", dir, issuer.srv.URL, waiterAPI, person,
				secondRoute, tc.observe, issued.Format(time.RFC3339Nano), fmt.Sprint(tc.expire))
			publisher.expect(t, "ready")
			waiter.expect(t, "ready")
			publisher.advance(t)
			publisher.expect(t, "write pending")
			if tc.observe != "new" {
				waiter.advance(t)
				waiter.expect(t, "start sampled")
			}
			if tc.observe == "live" {
				waiter.advance(t)
				waiter.expect(t, "lock held")
			}
			publisher.advance(t)
			publisher.expect(t, "request succeeded")
			publisher.wait(t)
			if tc.observe == "new" {
				waiter.advance(t)
				waiter.expect(t, "start sampled")
			}
			if tc.observe != "live" {
				waiter.advance(t)
				waiter.expect(t, "lock free")
			}
			waiter.expect(t, "request succeeded")
			waiter.wait(t)

			issuer.mu.Lock()
			rotations, families, revoked := issuer.refreshes, len(issuer.familyKey), len(issuer.revoked)
			issuer.mu.Unlock()
			if rotations != tc.rotations || families != 1 || revoked != 0 {
				t.Errorf("issuer recorded %d rotations, %d families and %d revocations, want %d, 1 and 0",
					rotations, families, revoked, tc.rotations)
			}
			first := lastProtectedRead(t, issuer, issuer.srv.URL, firstRoute)
			second := lastProtectedRead(t, issuer, waiterAPI, secondRoute)
			if first.ProofID == second.ProofID {
				t.Error("the processes reused a request proof")
			}
			if (first.ProofSubject == second.ProofSubject) != (tc.rotations == 1) {
				t.Error("the protected requests did not use the expected access successors")
			}
		})
	}
}

func lastProtectedRead(t *testing.T, issuer *fakeRoid, origin, route string) fakeHit {
	t.Helper()
	hits := issuer.hitsAt(origin, route)
	if len(hits) == 0 {
		t.Fatalf("no request reached %s", route)
	}
	hit := hits[len(hits)-1]
	if hit.Status != http.StatusOK || hit.ProofTarget != origin+route || hit.ProofID == "" || hit.ProofSubject == "" {
		t.Fatalf("request to %s did not succeed with a route-bound proof", route)
	}
	return hit
}

func TestRenewalProcess(t *testing.T) {
	if len(os.Args) != 11 || os.Args[2] != "--" {
		return
	}
	dir, issuer, apiURL, person, route, mode := os.Args[3], os.Args[4], os.Args[5], os.Args[6], os.Args[7], os.Args[8]
	issued, err := time.Parse(time.RFC3339Nano, os.Args[9])
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(apiURL)
	if err != nil {
		t.Fatal(err)
	}
	now := issued
	session := &Session{
		Issuer: issuer, Person: person, Client: NewClientWithAPI(issuer, apiURL),
		LockPath: filepath.Join(dir, "roid.lock"), ProofHosts: []string{origin.Host},
		Store: openTestEncryptedStore(t, filepath.Join(dir, "creds.enc")),
	}
	session.Client.Now = func() time.Time { return now }
	InstallProofTransport()

	input := bufio.NewScanner(os.Stdin)
	advance := func() {
		t.Helper()
		if !input.Scan() {
			t.Fatal("parent did not release the barrier")
		}
	}
	fmt.Println("ready")
	advance()

	var token string
	if mode == "refresh" || mode == "access" {
		store := &renewalProcessStore{
			Store: session.Store, accessItem: session.accessItem(), delayedItem: session.itemBase() + "." + mode,
			delay: func() {
				fmt.Println("write pending")
				advance()
				now = issued.Add(3 * time.Second)
			},
		}
		session.Store = store
		token, err = session.Bearer()
		if store.extraWrite {
			t.Error("renewal attempted a second protected write after committing access")
		}
	} else {
		now = issued.Add(2 * time.Second)
		if mode == "new" {
			now = issued.Add(4 * time.Second)
		}
		firstSample := true
		session.Client.Now = func() time.Time {
			if !firstSample {
				return now
			}
			firstSample = false
			requested := now
			fmt.Println("start sampled")
			advance()
			observeRenewalLock(t, session.LockPath, mode == "live")
			if os.Args[10] == "true" {
				now = issued.Add(31 * time.Second)
			}
			return requested
		}
		token, err = session.Bearer()
	}
	if err != nil {
		t.Fatalf("could not resolve access: %v", err)
	}
	result, err := api.NewClient(apiURL).Do(http.MethodGet, route, token, nil)
	if err != nil || !result.OK() {
		t.Fatalf("protected request failed: %v", err)
	}
	if t.Failed() {
		t.FailNow()
	}
	fmt.Println("request succeeded")
}

func observeRenewalLock(t *testing.T, path string, wantHeld bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	unlock, err := filelock.LockContext(ctx, path)
	if unlock != nil {
		unlock()
	}
	switch {
	case wantHeld && errors.Is(err, context.DeadlineExceeded):
		fmt.Println("lock held")
	case !wantHeld && err == nil:
		fmt.Println("lock free")
	default:
		t.Fatalf("session lock observation (want held = %t): %v", wantHeld, err)
	}
}

type renewalProcessStore struct {
	securestore.Store
	accessItem, delayedItem string
	delay                   func()
	accessCommitted         bool
	extraWrite              bool
}

func (s *renewalProcessStore) CheckWrite(sizes map[string]int) error {
	return s.Store.(*securestore.EncryptedFile).CheckWrite(sizes)
}

func (s *renewalProcessStore) Set(item string, raw []byte) error {
	if s.accessCommitted {
		s.extraWrite = true
		return errors.New("synthetic protected write failure after access commit")
	}
	if item == s.delayedItem {
		s.delay()
	}
	if err := s.Store.Set(item, raw); err != nil {
		return err
	}
	s.accessCommitted = item == s.accessItem
	return nil
}
