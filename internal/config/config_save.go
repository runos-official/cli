package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// Save atomically replaces the config with an owner-only file.
func (c *Config) Save() error {
	path, unlock, err := lockConfig()
	if err != nil {
		return err
	}
	defer unlock()
	return c.saveLocked(path)
}

// UpdateLocal reads the current config and applies update under the same lock as Save.
// An update that returns true commits the change. The receiver takes the current config.
func (c *Config) UpdateLocal(update func(*Config) bool) (bool, error) {
	path, unlock, err := lockConfig()
	if err != nil {
		return false, err
	}
	defer unlock()
	current, err := loadLocal(path)
	if err != nil {
		return false, err
	}
	changed := update(current)
	if changed {
		if err := current.saveLocked(path); err != nil {
			return false, err
		}
	}
	*c = *current
	return changed, nil
}

// ClearRoidSignInIfCurrent clears the receiver's Roid record if it still matches the saved sign-in.
// The receiver takes the latest config so the caller can continue with any newer sign-in.
func (c *Config) ClearRoidSignInIfCurrent() error {
	if c.Roid == nil {
		return nil
	}
	_, err := c.UpdateLocal(func(current *Config) bool {
		if !c.MatchesRoidSignIn(current) {
			return false
		}
		current.Roid = nil
		return true
	})
	return err
}

// MatchesRoidSignIn compares the recorded Roid sign-in and its sign-in time.
func (c *Config) MatchesRoidSignIn(other *Config) bool {
	if c.Roid == nil || other.Roid == nil {
		return c.Roid == other.Roid
	}
	return *c.Roid == *other.Roid && c.SignedInAt == other.SignedInAt
}

func lockConfig() (path string, unlock func(), err error) {
	path, err = configPath()
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", nil, err
	}
	// Keep the lock on a sibling because Save replaces the config file.
	unlock, err = filelock.Lock(path + ".lock")
	return path, unlock, err
}

func (c *Config) saveLocked(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return securestore.WriteFileAtomic(path, data, 0o600)
}
