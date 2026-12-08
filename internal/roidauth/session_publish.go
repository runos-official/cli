package roidauth

import (
	"errors"
	"fmt"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// LoginPublisher publishes the sign-in record under the session lock. It calls
// writeCredentials once before saving the new record.
type LoginPublisher func(id Identity, previousGeneration, generation string, writeCredentials func() error) error

func (s *Session) publishLogin(id Identity, tokens Tokens, key *Key, issuedAt time.Time, publish LoginPublisher) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return err
	}
	defer unlock()

	base := s.itemBaseFor(id.PersonID)
	refreshItem, keyItem := base+".refresh", base+".key"
	previousRefresh, err := s.readOptionalItem(refreshItem)
	if err != nil {
		return err
	}
	previousKey, err := s.readOptionalItem(keyItem)
	if err != nil {
		return err
	}
	var refreshWritten, keyWritten bool
	seed := key.Seed()
	write := func() error {
		// Change the generation before replacing the token. An interrupted
		// write must not make the old record select a new token.
		if err := s.Store.Set(keyItem, seed); err != nil {
			return err
		}
		keyWritten = true
		if err := s.Store.Set(refreshItem, []byte(tokens.RefreshToken)); err != nil {
			return err
		}
		refreshWritten = true
		return nil
	}
	if publish == nil {
		err = write()
	} else {
		err = publish(id, credentialGeneration(previousKey), credentialGeneration(seed), write)
	}
	if err != nil {
		if refreshWritten {
			if restoreErr := s.restoreLoginItem(refreshItem, previousRefresh); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
		}
		if keyWritten {
			err = errors.Join(err, s.restoreLoginItem(keyItem, previousKey))
		}
		return err
	}
	if s.Person != id.PersonID {
		s.forgetAccess()
	}
	s.Person = id.PersonID
	s.remember(s.publishAccess(tokens, key, issuedAt, ""), key)
	return nil
}

func (s *Session) restoreLoginItem(item string, prior []byte) error {
	var err error
	if prior == nil {
		err = s.Store.Delete(item)
		if errors.Is(err, securestore.ErrNotFound) {
			return nil
		}
	} else {
		err = s.Store.Set(item, prior)
	}
	if err != nil {
		return fmt.Errorf("could not restore the previous sign-in: %w", err)
	}
	return nil
}
