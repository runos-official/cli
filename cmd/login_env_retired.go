package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

// retiredEnvironment is the CDN environment that no longer exists. A config on it moves to the CDN
// default at the next sign-in.
const retiredEnvironment = "beta"

// prepareRetiredRoidSignIn captures the sign-in before cleanup can run concurrently with login.
var prepareRetiredRoidSignIn = captureRecordedRoidSignIn

// endSignInWait bounds how long a sign-in waits for cleanup of the retired sign-in.
var endSignInWait = 3 * time.Second

var errRoidCleanupPending = errors.New("cleanup of the previous sign-in is still pending")

func captureRetirementWithin(cfg *config.Config, wait time.Duration) (finishRetirement, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	type result struct {
		finish finishRetirement
		err    error
	}
	prepare := prepareRetiredRoidSignIn
	done := make(chan result, 1)
	go func() {
		finish, err := prepare(ctx, cfg)
		done <- result{finish, err}
	}()
	select {
	case got := <-done:
		if ctx.Err() == nil {
			return got.finish, got.err
		}
	case <-ctx.Done():
	}
	return nil, errRoidCleanupPending
}

func endSignInWithin(ctx context.Context, cfg *config.Config, finish finishRetirement) error {
	if finish == nil {
		return nil
	}
	if ctx.Err() != nil {
		return errRoidCleanupPending
	}
	// The caller can time out while cleanup still holds the session lock.
	// The cleanup goroutine owns its copy of the config in that case.
	updated := cfg.Clone()
	done := make(chan error, 1)
	go func() {
		done <- finish(ctx, func(remove func() error) error {
			return updated.CompleteRoidRetirement(ctx, remove)
		})
	}()
	select {
	case err := <-done:
		*cfg = updated
		return err
	case <-ctx.Done():
		return errRoidCleanupPending
	}
}

/*
moveOffRetiredEnvironment moves a config on a retired environment to the CDN default, at sign-in.

The return values report whether the config moved and whether cleanup needs a retry.
A config belongs to the retired environment when its label and URLs agree, or when both URLs
match the CDN entry. Keep custom environments and processes with RUNOS_API_URL set.
When the CDN cannot be read, continue sign-in with the current config.

URLs, label and issuer come from the CDN default. Keep the recorded roid sign-in until local
cleanup completes. Clear all other saved credentials for the retired environment. Report the
environment change on stderr and through a JSON notice event.

This runs at sign-in only. A command start would put a network read, a config write and a session
end in front of every command, including the root-only VPN ones that must not do either.
*/
func moveOffRetiredEnvironment(cmd *cobra.Command, cfg *config.Config, report signInReporter) (bool, error) {
	if os.Getenv("RUNOS_API_URL") != "" {
		return false, nil
	}
	switch env := cfg.GetEnv(); {
	case env == retiredEnvironment:
	case env == config.EnvCustom && couldBeCDNEntry(cfg):
	default:
		return false, nil
	}
	// Select the recorded sign-in before the catalog read can overlap a replacement.
	before := cfg.Clone()
	captureStarted := time.Now()
	finish, cleanupErr := captureRetirementWithin(&before, endSignInWait)
	cleanupRemaining := endSignInWait - time.Since(captureStarted)
	if cleanupErr != nil && before.GetEnv() == retiredEnvironment {
		return false, retiredEnvironmentCaptureError(&before, cleanupErr, cleanupRemaining)
	}
	rc, err := cdnConfig()
	if err != nil || rc == nil {
		return false, nil
	}
	target, ok := rc.Environments[rc.Default]
	if !ok || rc.Default == retiredEnvironment {
		return false, nil
	}
	if before.GetEnv() == config.EnvCustom && !onRetiredEntry(&before, rc) {
		return false, nil
	}
	if cleanupErr != nil {
		return false, retiredEnvironmentCaptureError(&before, cleanupErr, cleanupRemaining)
	}

	// The catalog has its own timeout. Spend the rest of the cleanup budget on local
	// publication and retirement together.
	ctx, cancel := context.WithTimeout(context.Background(), cleanupRemaining)
	defer cancel()
	moved, err := cfg.UpdateLocalContext(ctx, func(current *config.Config) bool {
		env := current.GetEnv()
		if env != retiredEnvironment && (env != config.EnvCustom || !onRetiredEntry(current, rc)) {
			return false
		}
		if !before.MatchesRoidSignIn(current) {
			return false
		}
		retired := current.Roid
		current.ClearSession()
		current.Roid = retired
		current.ApplyEnvironment(rc.Default, target.Domains.Console, target.Domains.APIURL())
		if err := current.ApplyEnvironmentAuth(target.Auth); err != nil {
			current.AuthIssuer = ""
		}
		return true
	})
	if err != nil {
		return false, retiredEnvironmentMoveError(err)
	}
	if !moved {
		return false, nil
	}

	// The person reads this before the revoke starts, so a host that does not answer is never a
	// silent wait.
	message := fmt.Sprintf("The %s environment is retired, so this CLI now uses the %s environment. Sign in again to continue.", retiredEnvironment, rc.Default)
	fmt.Fprintln(cmd.ErrOrStderr(), message)
	if n, ok := report.(signInNoticer); ok {
		n.Notice("environment_retired", message)
	}
	return true, reportRoidSignOut(cmd, endSignInWithin(ctx, cfg, finish))
}

func retiredEnvironmentCaptureError(before *config.Config, err error, remaining time.Duration) error {
	if !errors.Is(err, roidauth.ErrCredentialGenerationMismatch) {
		return retiredEnvironmentMoveError(err)
	}
	// Wait for an in-flight publication before deciding whether logout is safe to suggest.
	ctx, cancel := context.WithTimeout(context.Background(), remaining)
	defer cancel()
	saved := before.Clone()
	if _, readErr := saved.UpdateLocalContext(ctx, func(*config.Config) bool { return false }); readErr != nil {
		return retiredEnvironmentMoveError(readErr)
	}
	if !before.MatchesRoidSignIn(&saved) || before.AuthIssuer != saved.AuthIssuer || before.GetEnv() != saved.GetEnv() {
		return fmt.Errorf("the saved sign-in changed during retirement. Run 'runos login' again to retry: %w", err)
	}
	return fmt.Errorf("could not move off the retired environment. Run 'runos logout', then 'runos login': %w", err)
}

func retiredEnvironmentMoveError(err error) error {
	return fmt.Errorf("could not move off the retired environment. Run 'runos login' again to retry: %w", err)
}

// onRetiredEntry reports whether the config's console and API URLs are the CDN's entry for the
// retired environment.
func onRetiredEntry(cfg *config.Config, rc *config.RemoteConfig) bool {
	entry, ok := rc.Environments[retiredEnvironment]
	if !ok {
		return false
	}
	return cfg.ConsoleURL == entry.Domains.Console && cfg.ConductorURL == entry.Domains.APIURL()
}
