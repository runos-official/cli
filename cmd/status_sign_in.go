package cmd

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
)

// signInState is what the two reads of `runos status` say about a browser sign-in.
type signInState struct {
	token string
	// err is why there is no token: the sign-in ended, or the read did not complete.
	err error
	// probe is what RunOS says about the token, and known says that the answer was a clear one.
	probe sessionProbe
	known bool
	// gate is set when RunOS refused this version of the CLI, which says nothing about the sign-in.
	gate error
}

// readSignInState asks for a token of the recorded sign-in and then asks RunOS about that token.
// ctx ends the wait for the session lock and the profile read, but not a renewal that was sent.
func readSignInState(ctx context.Context, cfg *config.Config) signInState {
	token, err := auth.ResolveTokenContext(ctx, cfg)
	if err != nil {
		return signInState{err: err, gate: gateOf(err)}
	}
	probe, known, gate := probeSessionContext(ctx, cfg, token)
	return signInState{token: token, probe: probe, known: known, gate: gate}
}

// over reports whether the sign-in is known to be over. A read that failed does not say so.
func (s signInState) over() bool {
	return errors.Is(s.err, auth.ErrNotAuthenticated) || s.known && !s.probe.accepted
}

// signInIsOver reports whether `runos status` would report the recorded browser sign-in as signed
// out. A key in the environment hides the sign-in, so nothing is known about it then.
//
// The read runs beside the caller, so that an end of ctx returns at once with false. reads holds the
// read until it has ended. A renewal on its way then still stores its token, whose only copy is in
// the answer.
func signInIsOver(ctx context.Context, cfg *config.Config, reads *sync.WaitGroup) bool {
	if resolveAuthMethod(cfg, os.Getenv(auth.APIKeyEnvVar)) != authRoid {
		return false
	}
	over := make(chan bool, 1)
	reads.Go(func() { over <- readSignInState(ctx, cfg).over() })
	select {
	case result := <-over:
		return result
	case <-ctx.Done():
		return false
	}
}
