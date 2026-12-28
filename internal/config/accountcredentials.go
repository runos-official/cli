package config

import (
	"sort"
	"time"
)

// KnownAccount stores an account that used this CLI: its metadata, and the
// API key that opens it, when there is one.
type KnownAccount struct {
	AccountID  string `json:"account_id"`
	AddedAt    string `json:"added_at"`
	LastUsedAt string `json:"last_used_at"`
	Active     bool   `json:"active"`
	/*
	   The API key for THIS account, kept so switching back does not mean
	   entering it again. A sign-in is not stored here: it belongs to a person
	   and opens every account that person is a member of.

	   Stored in the same 0600 file as the active credential, because that is
	   what it is: the same secret, for an account that is not current.
	*/
	APIKey     string `json:"api_key,omitempty"`
	SignedInAt string `json:"signed_in_at,omitempty"`
}

// RememberAccount adds an account or marks an existing account as active.
func (c *Config) RememberAccount(accountID, usedAt string) {
	if c == nil || accountID == "" {
		return
	}
	if usedAt == "" {
		usedAt = time.Now().UTC().Format(time.RFC3339)
	}
	found := false
	for i := range c.KnownAccounts {
		c.KnownAccounts[i].Active = c.KnownAccounts[i].AccountID == accountID
		if c.KnownAccounts[i].AccountID == accountID {
			found = true
			c.KnownAccounts[i].LastUsedAt = usedAt
			if c.KnownAccounts[i].AddedAt == "" {
				c.KnownAccounts[i].AddedAt = usedAt
			}
		}
	}
	if !found {
		c.KnownAccounts = append(c.KnownAccounts, KnownAccount{
			AccountID: accountID, AddedAt: usedAt, LastUsedAt: usedAt, Active: true,
		})
	}
	sort.SliceStable(c.KnownAccounts, func(i, j int) bool {
		return c.KnownAccounts[i].AddedAt < c.KnownAccounts[j].AddedAt
	})
}

// rememberAPIKey stores one account's API key beside its metadata.
func (c *Config) rememberAPIKey(accountID, apiKey, signedInAt string) {
	if c == nil || accountID == "" {
		return
	}
	for i := range c.KnownAccounts {
		if c.KnownAccounts[i].AccountID != accountID {
			continue
		}
		c.KnownAccounts[i].APIKey = apiKey
		c.KnownAccounts[i].SignedInAt = signedInAt
	}
}

/*
ActivateStoredAccount makes a remembered account current with its stored API key.

Reports false when there is nothing stored for that account, which is the
caller's signal to fall back to a sign-in. It does NOT report whether the key
still works: finding that out costs a network call the caller makes anyway.

The default cluster is dropped on a real account change for the same reason it
is on a sign-in: cluster ids are scoped to an account, so one carried across is
not stale, it is guaranteed wrong.
*/
func (c *Config) ActivateStoredAccount(accountID, usedAt string) bool {
	if c == nil || accountID == "" {
		return false
	}
	for i := range c.KnownAccounts {
		account := c.KnownAccounts[i]
		if account.AccountID != accountID {
			continue
		}
		if account.APIKey == "" {
			return false
		}
		c.forgetDefaultClusterOnAccountChange(accountID)
		c.AccountID = accountID
		c.APIKey = account.APIKey
		if account.SignedInAt != "" {
			c.SignedInAt = account.SignedInAt
		}
		c.RememberAccount(accountID, usedAt)
		return true
	}
	return false
}

// ActivateAccount makes accountID the active account of a sign-in. A sign-in is not bound to one
// account, so it stays. The default cluster is dropped on a real change, as ActivateStoredAccount does.
func (c *Config) ActivateAccount(accountID, usedAt string) {
	c.forgetDefaultClusterOnAccountChange(accountID)
	c.AccountID = accountID
	c.RememberAccount(accountID, usedAt)
}

// HasStoredCredential reports whether an API key is stored for an account.
func (c *Config) HasStoredCredential(accountID string) bool {
	if c == nil {
		return false
	}
	for _, account := range c.KnownAccounts {
		if account.AccountID == accountID {
			return account.APIKey != ""
		}
	}
	return false
}

// ClearActiveAccount preserves known accounts and clears their active state.
func (c *Config) ClearActiveAccount() {
	for i := range c.KnownAccounts {
		c.KnownAccounts[i].Active = false
	}
}

// ForgetAccount removes one account from local metadata.
func (c *Config) ForgetAccount(accountID string) bool {
	found := false
	kept := c.KnownAccounts[:0]
	for _, account := range c.KnownAccounts {
		if account.AccountID == accountID {
			found = true
			continue
		}
		kept = append(kept, account)
	}
	c.KnownAccounts = kept
	return found
}
