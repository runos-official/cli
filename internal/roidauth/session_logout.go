package roidauth

import (
	"errors"
	"strings"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// LogoutError reports failures in revocation and local cleanup.
// A nil Local means local cleanup completed.
type LogoutError struct {
	Local      error
	Revocation error
}

// Error describes the unsuccessful operations.
func (e *LogoutError) Error() string {
	var messages []string
	if e.Local != nil {
		messages = append(messages, "could not remove local sign-in credentials: "+e.Local.Error())
	}
	if e.Revocation != nil {
		messages = append(messages, "the server did not confirm sign-out: "+e.Revocation.Error())
	}
	return strings.Join(messages, ". ")
}

// Unwrap exposes the causes of the failed steps.
func (e *LogoutError) Unwrap() error {
	return errors.Join(e.Local, e.Revocation)
}

// Logout attempts to revoke the token family and remove the local credentials.
// Keep the person on the session while local cleanup needs a retry.
func (s *Session) Logout() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Person == "" {
		return nil
	}
	if s.Store == nil {
		return &LogoutError{Local: &securestore.NoSecureStoreError{Reason: "no secure store"}}
	}
	s.forgetAccess()
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return &LogoutError{Local: err}
	}
	defer unlock()
	defaultRegistry.invalidate(s.proofScope())
	result := &LogoutError{Revocation: s.revokeStoredSignIn()}
	if err := s.deleteSignIn(s.keyItem(), s.refreshItem()); err != nil {
		result.Local = err
		return result
	}
	s.Person = ""
	if result.Revocation != nil {
		return result
	}
	return nil
}

func (s *Session) deleteSignIn(keyItem, refreshItem string) error {
	// Keep the refresh token available until local cleanup succeeds.
	for _, item := range []string{keyItem, strings.TrimSuffix(keyItem, ".key") + ".access", refreshItem} {
		if err := s.Store.Delete(item); err != nil && !errors.Is(err, securestore.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Session) revokeStoredSignIn() error {
	token, err := s.Store.Get(s.refreshItem())
	if errors.Is(err, securestore.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Client.Logout(string(token))
}
