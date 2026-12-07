package config

import "testing"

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
			err := stale.PublishRoidLogin(record, "", "acct-one", func() error {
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
