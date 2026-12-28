package config

// LeaveOutcome says what leaving an account did to the active account.
type LeaveOutcome int

const (
	// LeaveKeptActive means the person left an account the config is not on. The active account stays.
	LeaveKeptActive LeaveOutcome = iota
	// LeaveMovedToDefault means the person left the active account, and their sign-in now opens their
	// default account.
	LeaveMovedToDefault
	// LeaveNoAccount means the person left the active account and has no default account to move to.
	// Their sign-in stays.
	LeaveNoAccount
	// LeaveSignedOut means the active credential was an API key of the account that was left, and no
	// person is signed in.
	LeaveSignedOut
)

/*
LeaveAccount updates the config after the signed-in person left an account.

A stored API key for that account is kept in the list of known accounts: it is not the sign-in.

When the person left the ACTIVE account, their sign-in moves to defaultAccountID. A sign-in belongs to
a person and not to an account, so leaving the last account does not end it. It also takes over when
the active credential was an API key of the account that was left.
*/
func (c *Config) LeaveAccount(leftAccountID, defaultAccountID, usedAt string) LeaveOutcome {
	if c == nil || leftAccountID == "" || c.AccountID != leftAccountID {
		return LeaveKeptActive
	}
	c.APIKey, c.SignedInAt = "", ""
	signedIn := c.HasRoidSignIn()
	if signedIn {
		c.SignedInAt = c.Roid.SignedInAt
	}
	if signedIn && defaultAccountID != "" && defaultAccountID != leftAccountID {
		c.ActivateAccount(defaultAccountID, usedAt)
		return LeaveMovedToDefault
	}
	c.AccountID, c.DefaultClusterID = "", ""
	c.ClearActiveAccount()
	if signedIn {
		return LeaveNoAccount
	}
	return LeaveSignedOut
}
