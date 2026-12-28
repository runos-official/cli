package cmd

import (
	"testing"

	"github.com/runos-official/cli/internal/api"
)

func memberships(ids ...string) []api.UserAccount {
	accounts := make([]api.UserAccount, 0, len(ids))
	for _, id := range ids {
		accounts = append(accounts, api.UserAccount{AID: id})
	}
	return accounts
}

func TestHasMembership(t *testing.T) {
	cases := []struct {
		name      string
		accounts  []api.UserAccount
		accountID string
		want      bool
	}{
		{"listed", memberships("aaaaa", "bbbbb"), "bbbbb", true},
		{"not listed", memberships("aaaaa"), "bbbbb", false},
		{"nil list", nil, "aaaaa", false},
		// A row with no id must not make an empty request look like a member.
		{"empty id never matches", []api.UserAccount{{AID: ""}}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasMembership(tc.accounts, tc.accountID); got != tc.want {
				t.Fatalf("hasMembership = %v, want %v", got, tc.want)
			}
		})
	}
}
