package roidauth

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// LoginPublisher publishes the sign-in record under the session lock. It calls
// writeCredentials once before saving the new record. A wait of its own ends with ctx, and it
// saves no new record after ctx ended.
type LoginPublisher func(ctx context.Context, id Identity, previousGeneration, generation string, writeCredentials func() error) error

func (s *Session) publishLogin(ctx context.Context, id Identity, tokens Tokens, key *Key, issuedAt time.Time, publish LoginPublisher) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.LockContext(ctx, s.LockPath)
	if err != nil {
		return err
	}
	defer unlock()

	base := s.itemBaseFor(id.PersonID)
	refreshItem, keyItem := base+".refresh", base+".key"
	// A stop can be why a step of the store failed: it also ends the programs that a store runs.
	previousRefresh, err := s.readOptionalItem(refreshItem)
	if err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	previousKey, err := s.readOptionalItem(keyItem)
	if err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	var refreshTried, keyTried bool
	seed := key.Seed()
	set := func(item string, secret []byte) error {
		err := s.Store.Set(item, secret)
		return cmp.Or(ctx.Err(), err)
	}
	write := func() error {
		// A sign-in that was stopped writes nothing.
		if err := ctx.Err(); err != nil {
			return err
		}
		// Change the generation before replacing the token. An interrupted
		// write must not make the old record select a new token.
		keyTried = true
		if err := set(keyItem, seed); err != nil {
			return err
		}
		refreshTried = true
		return set(refreshItem, []byte(tokens.RefreshToken))
	}
	if publish == nil {
		err = write()
	} else {
		err = publish(ctx, id, credentialGeneration(previousKey), credentialGeneration(seed), write)
	}
	if err != nil {
		// A write can change its item and then fail, because a store reads the item back. So each
		// write that started is restored, and one failed restore does not skip the other.
		var refreshErr, keyErr error
		if refreshTried {
			refreshErr = s.restoreLoginItem(refreshItem, previousRefresh)
		}
		if keyTried {
			keyErr = s.restoreLoginItem(keyItem, previousKey)
		}
		if lost := errors.Join(refreshErr, keyErr); lost != nil {
			return &unrestoredError{cause: err, restore: lost}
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
	// A write can fail and leave its item as it was. A store that takes no write must not then
	// report that the previous sign-in is lost.
	now, err := s.readOptionalItem(item)
	if err == nil && (now == nil) == (prior == nil) && bytes.Equal(now, prior) {
		return nil
	}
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
