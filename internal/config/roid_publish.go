package config

import (
	"context"
	"errors"
)

// ErrSignInChanged means that another command changed the recorded sign-in after this command read
// it. A sign-in that waits for an approval must not undo what the other command did.
var ErrSignInChanged = errors.New("another command changed the sign-in while you approved this one. This command changed nothing. Run it again")

// PublishRoidLogin writes the credential pair and its config record. The caller
// holds the session lock before this method takes the config lock. The receiver is the config that
// the command read before the approval: a sign-in that differs from it on disk is ErrSignInChanged.
// ctx ends the wait for the config lock, and an ended ctx saves no new record.
func (c *Config) PublishRoidLogin(ctx context.Context, record RoidSignIn, previousGeneration, accountID string, writeCredentials func() error) error {
	path, unlock, err := lockConfigContext(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := loadLocal(path)
	if err != nil && !errors.Is(err, ErrConfigNotFound) {
		return err
	}
	if current == nil {
		fallback := c.Clone()
		current = &fallback
	}
	// Credential item names include the issuer spelling used by the login.
	if current.AuthIssuer != record.Issuer {
		return errors.New("the authentication issuer changed during sign-in. Run 'runos login' again")
	}
	if !c.signInUnchanged(current) {
		return ErrSignInChanged
	}
	// Bind a legacy record before overwriting its shared slots. Even if the
	// process stops before saving the new record, retirement can reject a mismatch.
	if previousGeneration != "" && current.Roid != nil &&
		current.Roid.Issuer == record.Issuer && current.Roid.PersonID == record.PersonID &&
		current.Roid.Generation == "" {
		current.Roid.Generation = previousGeneration
		if err := current.saveLocked(path); err != nil {
			return err
		}
	}
	if err := writeCredentials(); err != nil {
		return err
	}
	// The save of the record commits the sign-in. A stopped sign-in does not get there.
	if err := ctx.Err(); err != nil {
		return err
	}
	current.ApplyRoidLogin(record.Issuer, record.PersonID, accountID, record.SignedInAt)
	current.Roid.Generation = record.Generation
	current.Roid.Name, current.Roid.Email = record.Name, record.Email
	if err := current.saveLocked(path); err != nil {
		return err
	}
	*c = *current
	return nil
}

// signInUnchanged reports whether current holds the sign-in that c holds: the same stored API key,
// and the same recorded person, issuer, sign-in time and generation. A token renewal and an account
// switch of a sign-in change none of them. A record that c read without a generation matches any,
// because an old record gets its generation later.
func (c *Config) signInUnchanged(current *Config) bool {
	if c.APIKey != current.APIKey {
		return false
	}
	if c.Roid == nil || current.Roid == nil {
		return c.Roid == nil && current.Roid == nil
	}
	read, now := *c.Roid, *current.Roid
	if read.Generation == "" {
		now.Generation = ""
	}
	return sameSignIn(read, now)
}
