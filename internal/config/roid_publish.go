package config

import "errors"

// PublishRoidLogin writes the credential pair and its config record. The caller
// holds the session lock before this method takes the config lock.
func (c *Config) PublishRoidLogin(record RoidSignIn, previousGeneration, accountID string, writeCredentials func() error) error {
	path, unlock, err := lockConfig()
	if err != nil {
		return err
	}
	defer unlock()
	current, err := loadLocal(path)
	if err != nil && !errors.Is(err, ErrConfigNotFound) {
		return err
	}
	// Bind a legacy record before overwriting its shared slots. Even if the
	// process stops before saving the new record, retirement can reject a mismatch.
	if previousGeneration != "" && current != nil && current.Roid != nil &&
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
	next := c.Clone()
	next.ApplyRoidLogin(record.Issuer, record.PersonID, accountID, record.SignedInAt)
	next.Roid.Generation = record.Generation
	if err := next.saveLocked(path); err != nil {
		return err
	}
	*c = next
	return nil
}
