package config

import (
	"context"
	"errors"
	"testing"
)

func TestRoidPublicationUsesTheSavedAccountAndIssuer(t *testing.T) {
	for _, test := range []struct {
		name, savedIssuer, savedAccount, cluster string
		refuse                                   bool
	}{
		{name: "same account retains saved cluster", savedIssuer: "https://id.example.com", savedAccount: "acct-one", cluster: "newcluster"},
		{name: "account change clears saved cluster", savedIssuer: "https://id.example.com", savedAccount: "acct-two"},
		{name: "issuer change refuses before writing credentials", savedIssuer: "https://other.example.com", savedAccount: "acct-one", cluster: "newcluster", refuse: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			saveTestDir(t)
			stale := &Config{AuthIssuer: "https://id.example.com", AccountID: "acct-one", DefaultClusterID: "oldcluster"}
			current := &Config{AuthIssuer: test.savedIssuer, AccountID: test.savedAccount, DefaultClusterID: "newcluster"}
			if err := current.Save(); err != nil {
				t.Fatal(err)
			}
			writes := 0
			record := RoidSignIn{Issuer: stale.AuthIssuer, PersonID: "p_example", Generation: "synthetic-generation"}
			err := stale.PublishRoidLogin(context.Background(), record, "", "acct-one", func() error {
				writes++
				return nil
			})
			if test.refuse {
				if err == nil || writes != 0 {
					t.Fatalf("changed issuer returned %v after %d credential writes", err, writes)
				}
			} else if err != nil || writes != 1 {
				t.Fatalf("publication returned %v after %d credential writes", err, writes)
			}
			saved, err := LoadLocal()
			if err != nil {
				t.Fatal(err)
			}
			if saved.DefaultClusterID != test.cluster || saved.AuthIssuer != test.savedIssuer {
				t.Errorf("publication changed the saved cluster or issuer: %+v", saved)
			}
		})
	}
}

// A sign-in that another command changed while this one waited for the approval is not overwritten.
func TestRoidPublicationRefusesWhenTheRecordedSignInChanged(t *testing.T) {
	const issuer = "https://id.example.com"
	signedIn := func(person, at, generation string) *Config {
		return &Config{AuthIssuer: issuer, AccountID: "acct-one", SignedInAt: at,
			Roid: &RoidSignIn{Issuer: issuer, PersonID: person, SignedInAt: at, Generation: generation}}
	}
	first := func() *Config { return signedIn("p_first", "2026-01-01T00:00:00Z", "generation-one") }
	signedOut := func() *Config { return &Config{AuthIssuer: issuer} }
	for _, test := range []struct {
		name         string
		loaded, disk *Config
		refuse       bool
	}{
		{name: "another person", loaded: first(), disk: signedIn("p_other", "2026-01-02T00:00:00Z", "generation-two"), refuse: true},
		{name: "the same person again", loaded: first(), disk: signedIn("p_first", "2026-01-02T00:00:00Z", "generation-two"), refuse: true},
		{name: "the same person in the same second", loaded: first(), disk: signedIn("p_first", "2026-01-01T00:00:00Z", "generation-two"), refuse: true},
		{name: "a logout", loaded: first(), disk: signedOut(), refuse: true},
		{name: "a first sign-in by another command", loaded: signedOut(), disk: first(), refuse: true},
		{name: "another stored API key", loaded: &Config{AuthIssuer: issuer, APIKey: "synthetic-one"}, disk: &Config{AuthIssuer: issuer, APIKey: "synthetic-two"}, refuse: true},
		{name: "an account switch", loaded: first(), disk: func() *Config {
			c := first()
			c.ActivateAccount("acct-two", "2026-01-02T00:00:00Z")
			return c
		}()},
		{name: "an old record that got its generation", loaded: signedIn("p_first", "2026-01-01T00:00:00Z", ""), disk: first()},
		// An older CLI drops the name and the address when it saves, and changes no sign-in.
		{name: "a record whose names an older CLI dropped", loaded: func() *Config {
			c := first()
			c.Roid.Name, c.Roid.Email = "Alice Example", "alice@example.com"
			return c
		}(), disk: first()},
		{name: "nothing changed while signed out", loaded: signedOut(), disk: signedOut()},
	} {
		t.Run(test.name, func(t *testing.T) {
			saveTestDir(t)
			if err := test.disk.Save(); err != nil {
				t.Fatal(err)
			}
			writes := 0
			record := RoidSignIn{Issuer: issuer, PersonID: "p_new", Generation: "generation-new"}
			err := test.loaded.PublishRoidLogin(context.Background(), record, "", "acct-one", func() error {
				writes++
				return nil
			})
			saved, loadErr := LoadLocal()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if !test.refuse {
				if err != nil || writes != 1 || saved.Roid == nil || saved.Roid.PersonID != "p_new" {
					t.Fatalf("publication returned %v after %d credential writes", err, writes)
				}
				return
			}
			if err == nil || writes != 0 {
				t.Fatalf("publication returned %v after %d credential writes, want a refusal before any write", err, writes)
			}
			if !test.disk.MatchesRoidSignIn(saved) || saved.APIKey != test.disk.APIKey {
				t.Errorf("the refusal changed the saved sign-in: %+v", saved.Roid)
			}
		})
	}
}

// The save of the record commits a sign-in, so a stop during the credential writes saves none.
func TestRoidPublicationSavesNoRecordAfterAStop(t *testing.T) {
	const issuer = "https://id.example.com"
	saveTestDir(t)
	loaded := &Config{AuthIssuer: issuer}
	if err := loaded.Save(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := loaded.PublishRoidLogin(ctx, RoidSignIn{Issuer: issuer, PersonID: "p_new", Generation: "generation-new"}, "", "acct-one", func() error {
		cancel()
		return nil
	})

	saved, loadErr := LoadLocal()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !errors.Is(err, context.Canceled) || saved.Roid != nil {
		t.Fatalf("publication returned %v and saved %+v", err, saved.Roid)
	}
}

// The record holds the name and the address of the person who signed in.
func TestRoidPublicationRecordsTheNames(t *testing.T) {
	const issuer = "https://id.example.com"
	saveTestDir(t)
	loaded := &Config{AuthIssuer: issuer}
	if err := loaded.Save(); err != nil {
		t.Fatal(err)
	}
	record := RoidSignIn{Issuer: issuer, PersonID: "p_new", Generation: "generation-new", Name: "Bob Example", Email: "bob@example.com"}

	if err := loaded.PublishRoidLogin(context.Background(), record, "", "acct-one", func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	saved, err := LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Roid == nil || saved.Roid.Name != "Bob Example" || saved.Roid.Email != "bob@example.com" {
		t.Errorf("record %+v, want the name and the address", saved.Roid)
	}
}
