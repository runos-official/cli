package roidauth

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// Retirement holds the credential generation selected when moving off an environment.
type Retirement struct {
	session              *Session
	person               string
	keyItem, refreshItem string
	generation           [sha256.Size]byte
	hasKey               bool
	refresh              []byte
}

// CaptureRetirement reads the current generation and its revocation token under the session lock.
func (s *Session) CaptureRetirement(expectedGeneration string) (*Retirement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Person == "" {
		return nil, ErrNotSignedIn
	}
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	key, err := s.readOptionalItem(s.keyItem())
	if err != nil {
		return nil, err
	}
	refresh, err := s.readOptionalItem(s.refreshItem())
	if err != nil {
		return nil, err
	}
	if expectedGeneration != "" && (len(key) != 0 || len(refresh) != 0) && credentialGeneration(key) != expectedGeneration {
		return nil, errors.New("the stored credentials do not match the recorded sign-in")
	}
	return &Retirement{
		session: s, person: s.Person, keyItem: s.keyItem(), refreshItem: s.refreshItem(),
		generation: sha256.Sum256(key), hasKey: len(key) != 0, refresh: bytes.Clone(refresh),
	}, nil
}

func credentialGeneration(seed []byte) string {
	digest := sha256.Sum256(seed)
	return hex.EncodeToString(digest[:])
}

// Finish revokes the captured family. It deletes the slots only if they still belong
// to that family. It calls updateConfig under the session lock with the same decision.
func (r *Retirement) Finish(updateConfig func(removed bool) error) error {
	s := r.session
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return &LogoutError{Local: err}
	}
	defer unlock()
	current, err := r.isCurrent()
	if err != nil {
		return &LogoutError{Local: err}
	}
	result := &LogoutError{}
	if len(r.refresh) != 0 {
		result.Revocation = s.Client.Logout(string(r.refresh))
	}
	if current {
		if err := s.deleteSignIn(r.keyItem, r.refreshItem); err != nil {
			result.Local = err
			return result
		}
		if s.Person == r.person {
			defaultRegistry.remove(s.access)
			s.access, s.key, s.accessExp, s.Person = "", nil, time.Time{}, ""
		}
	}
	result.Local = updateConfig(current)
	if result.Local != nil || result.Revocation != nil {
		return result
	}
	return nil
}

func (r *Retirement) isCurrent() (bool, error) {
	key, err := r.session.readOptionalItem(r.keyItem)
	if err != nil {
		return false, err
	}
	if len(key) != 0 {
		// Rotation changes the refresh token and keeps the proof key.
		return r.hasKey && sha256.Sum256(key) == r.generation, nil
	}
	// A prior cleanup can have removed the key while leaving the token.
	refresh, err := r.session.readOptionalItem(r.refreshItem)
	return bytes.Equal(refresh, r.refresh) || len(refresh) == 0, err
}

func (s *Session) readOptionalItem(item string) ([]byte, error) {
	data, err := s.Store.Get(item)
	if errors.Is(err, securestore.ErrNotFound) {
		return nil, nil
	}
	return data, err
}
