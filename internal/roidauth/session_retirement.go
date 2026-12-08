package roidauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// ErrCredentialGenerationMismatch means the stored proof key differs from the recorded generation.
var ErrCredentialGenerationMismatch = errors.New("the stored credentials do not match the recorded sign-in")

// Retirement holds the credential generation selected for sign-out.
type Retirement struct {
	session              *Session
	person               string
	keyItem, refreshItem string
	generation           [sha256.Size]byte
	hasKey               bool
	refresh              []byte
}

// CaptureRetirement reads the current generation and its revocation token under the session lock.
// verifyRecord, when supplied, checks that a legacy sign-in record is still current.
func (s *Session) CaptureRetirement(ctx context.Context, expectedGeneration string, verifyRecord func() error) (*Retirement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Person == "" {
		return nil, ErrNotSignedIn
	}
	unlock, err := filelock.LockContext(ctx, s.LockPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if verifyRecord != nil {
		if err := verifyRecord(); err != nil {
			return nil, err
		}
	}
	key, err := s.readOptionalItem(s.keyItem())
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	refresh, err := s.readOptionalItem(s.refreshItem())
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if expectedGeneration != "" && (len(key) != 0 || len(refresh) != 0) && credentialGeneration(key) != expectedGeneration {
		return nil, ErrCredentialGenerationMismatch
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

// Finish revokes the captured family and then checks the slots under the session lock.
// complete, if supplied, runs under that lock. Its remove function is nil for a replacement.
func (r *Retirement) Finish(ctx context.Context, complete func(remove func() error) error) error {
	result := &LogoutError{}
	if len(r.refresh) != 0 {
		result.Revocation = r.session.Client.logoutContext(ctx, string(r.refresh))
	}
	result.Local = r.finishLocal(ctx, complete)
	if result.Local != nil || result.Revocation != nil {
		return result
	}
	return nil
}

func (r *Retirement) finishLocal(ctx context.Context, complete func(func() error) error) error {
	s := r.session
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.LockContext(ctx, s.LockPath)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := r.isCurrent()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	removed := false
	var remove func() error
	if current {
		remove = func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			scope := s.proofScope()
			scope.person = r.person
			defaultRegistry.invalidate(scope)
			if err := s.deleteSignIn(r.keyItem, r.refreshItem); err != nil {
				return err
			}
			removed = true
			return nil
		}
	}
	if complete != nil {
		err = complete(remove)
	} else if remove != nil {
		err = remove()
	}
	if s.Person == r.person && (removed || !current && s.key != nil && sha256.Sum256(s.key.Seed()) == r.generation) {
		s.forgetAccess()
		s.Person = ""
	}
	return err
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
