package roidauth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

type accessRequest struct {
	at     time.Time
	active string
}

func (s *Session) observeAccessRequest() (accessRequest, error) {
	at := s.now()
	active, err := s.activeAccessPublication()
	return accessRequest{at: at, active: active}, err
}

// beginAccessPublication announces an exchange before the issuer can spend a
// credential. The lease remains held through the single protected access write.
func (s *Session) beginAccessPublication() (id string, release func(), err error) {
	if s.LockPath == "" {
		return "", func() {}, nil
	}
	id = rand.Text()
	witness := s.LockPath + ".publication"
	if err := securestore.WriteFileAtomic(witness, []byte(id), 0o600); err != nil {
		return "", nil, fmt.Errorf("could not record the credential exchange: %w", err)
	}
	release, err = filelock.Lock(witness + ".lock")
	if err != nil {
		return "", nil, fmt.Errorf("could not lock the credential exchange: %w", err)
	}
	return id, release, nil
}

// activeAccessPublication observes a publisher before taking the session lock.
// The marker contains only an opaque ID. A held lease alone does not identify
// the publication because another publisher may have replaced the marker.
func (s *Session) activeAccessPublication() (string, error) {
	if s.LockPath == "" {
		return "", nil
	}
	witness := s.LockPath + ".publication"
	id, err := os.ReadFile(witness)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("could not read the credential exchange: %w", err)
	}
	release, err := filelock.TryShared(witness + ".lock")
	if err != nil {
		return "", fmt.Errorf("could not inspect the credential exchange lock: %w", err)
	}
	if release != nil {
		release()
		return "", nil
	}
	current, err := os.ReadFile(witness)
	if err != nil {
		return "", fmt.Errorf("could not read the active credential exchange: %w", err)
	}
	if string(id) != string(current) {
		return "", nil
	}
	return string(id), nil
}
