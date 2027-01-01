package config

import (
	"context"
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
	return c.UpdateLocalContext(context.Background(), update)
}

// UpdateLocalContext applies an update to the current config within the lock deadline.
func (c *Config) UpdateLocalContext(ctx context.Context, update func(*Config) bool) (bool, error) {
	return c.updateLocal(ctx, func(current *Config) (bool, error) {
		return update(current), nil
	})
}

func (c *Config) updateLocal(ctx context.Context, update func(*Config) (bool, error)) (bool, error) {
	path, unlock, err := lockConfigContext(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	current, err := loadLocal(path)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	changed, err := update(current)
	if err != nil {
		return false, err
	}
	if changed {
		if err := current.saveLocked(path); err != nil {
			return false, err
		}
	}
	*c = *current
	return changed, nil
}

// CompleteRoidRetirement waits for the config lock before removing the captured credentials.
// It clears a matching record and loads the latest config. A nil remove only reloads the config.
func (c *Config) CompleteRoidRetirement(ctx context.Context, remove func() error) error {
	_, err := c.updateLocal(ctx, func(current *Config) (bool, error) {
		if remove == nil {
			return false, nil
		}
		if err := remove(); err != nil {
			return false, err
		}
		if c.Roid == nil || !c.MatchesRoidSignIn(current) {
			return false, nil
		}
		current.Roid = nil
		return true, nil
	})
	return err
}

// MatchesRoidSignIn compares the recorded Roid sign-in and its sign-in time.
func (c *Config) MatchesRoidSignIn(other *Config) bool {
	if c.Roid == nil || other.Roid == nil {
		return c.Roid == other.Roid
	}
	return sameSignIn(*c.Roid, *other.Roid) && c.SignedInAt == other.SignedInAt
}

func lockConfig() (path string, unlock func(), err error) {
	return lockConfigContext(context.Background())
}

func lockConfigContext(ctx context.Context) (path string, unlock func(), err error) {
	path, err = configPath()
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", nil, err
	}
	// Keep the lock on a sibling because Save replaces the config file.
	unlock, err = filelock.LockContext(ctx, path+".lock")
	return path, unlock, err
}

func (c *Config) saveLocked(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return securestore.WriteFileAtomic(path, data, 0o600)
}
