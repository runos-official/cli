package roidauth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Accept decides if the CLI keeps a credential that roid issued for id. No lock is held while it
// runs, so it may wait, and it returns when ctx ends. An error revokes the credential.
type Accept func(ctx context.Context, id Identity) error

// ErrSignInInterrupted means that Ctrl-C, SIGTERM, a closed terminal or the caller stopped a
// sign-in after roid issued its credential and before the CLI saved it.
var ErrSignInInterrupted = errors.New(stoppedBeforeSave + ". Nothing was changed")

const stoppedBeforeSave = "the sign-in was stopped before it was saved"

// unrestoredError is the failure of a sign-in that also could not put the previous one back.
type unrestoredError struct {
	cause, restore error
}

// Error gives the cause and each failed restore on one line.
func (e *unrestoredError) Error() string {
	cause := strings.TrimSuffix(e.cause.Error(), ".")
	if errors.Is(e.cause, ErrSignInInterrupted) {
		cause = stoppedBeforeSave // something did change
	}
	return cause + ". " + strings.ReplaceAll(e.restore.Error(), "\n", "; ") + ". Run 'runos login' again"
}

// Unwrap returns the cause.
func (e *unrestoredError) Unwrap() error { return e.cause }

// UnrevokedError is the failure of a sign-in whose new credential could not be revoked. Unwrap
// gives the cause of the failure alone, so that no part of the revocation passes for it.
type UnrevokedError struct {
	Cause, Revocation error
}

// Error adds the sentence of Note to the line of the cause.
func (e *UnrevokedError) Error() string {
	return strings.TrimSuffix(e.Cause.Error(), ".") + ". " + e.Note()
}

// Note says that the credential could not be revoked, and why. The reason is short, because the
// note follows the reason of the failure on one line that RunOS Desktop shows.
func (e *UnrevokedError) Note() string {
	why := "did not answer"
	var answer *Error
	if errors.As(e.Revocation, &answer) {
		why = "answered " + answer.Code
	}
	return "The new sign-in could not be revoked: the identity service " + why
}

// Unwrap returns the cause.
func (e *UnrevokedError) Unwrap() error { return e.Cause }

/*
FinishLogin does everything that follows the token answer, for each way to sign in. It reads who
signed in, asks accept, and publishes the credential and its record under the session lock.

Every error revokes the new credential and leaves the stored sign-in as it was. When the store
refuses to take the previous credential back, the error says so. From here until the record is
saved, Ctrl-C, SIGTERM and a closed terminal stop the sign-in with ErrSignInInterrupted and do not
end the process. accept and publish may be nil.
*/
func (s *Session) FinishLogin(ctx context.Context, tokens Tokens, key *Key, accept Accept, publish LoginPublisher) (Identity, error) {
	ctx, release := cancelOnSignal(ctx)
	defer release()
	return s.finishLogin(ctx, tokens, key, accept, publish)
}

func (s *Session) finishLogin(ctx context.Context, tokens Tokens, key *Key, accept Accept, publish LoginPublisher) (Identity, error) {
	issuedAt := s.now()
	id, err := s.keep(ctx, tokens, key, issuedAt, accept, publish)
	if err == nil {
		return id, nil
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		var unrestored *unrestoredError
		if errors.As(err, &unrestored) {
			unrestored.cause = ErrSignInInterrupted
		} else {
			err = ErrSignInInterrupted
		}
	}
	return Identity{}, s.discard(tokens, err)
}

// keep is FinishLogin without the revocation.
func (s *Session) keep(ctx context.Context, tokens Tokens, key *Key, issuedAt time.Time, accept Accept, publish LoginPublisher) (Identity, error) {
	if err := ctx.Err(); err != nil {
		return Identity{}, err
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		return Identity{}, errors.New("the identity service gave an answer without both tokens. Run the command again")
	}
	id, err := s.Client.identity(ctx, tokens.AccessToken, key)
	if err != nil {
		return Identity{}, fmt.Errorf("could not read who signed in, so the sign-in was not saved: %w", err)
	}
	if !personIDShape.MatchString(id.PersonID) {
		return Identity{}, errors.New("the identity service returned an unexpected person id")
	}
	id.Name, id.Email = tokens.Person.Name, tokens.Person.Email
	if accept != nil {
		if err := accept(ctx, id); err != nil {
			return Identity{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Identity{}, err
	}
	if err := s.publishLogin(ctx, id, tokens, key, issuedAt, publish); err != nil {
		return Identity{}, err
	}
	return id, nil
}

// discard revokes a credential that the CLI does not keep, and returns the reason. Either token
// ends the whole family. The revocation has its own deadline, the one of the client, because the
// sign-in can be the thing that was stopped.
func (s *Session) discard(tokens Tokens, reason error) error {
	token := cmp.Or(tokens.RefreshToken, tokens.AccessToken)
	if token == "" {
		return reason
	}
	if err := s.Client.Logout(token); err != nil {
		return &UnrevokedError{Cause: reason, Revocation: err}
	}
	return reason
}
