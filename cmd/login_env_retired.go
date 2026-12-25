package cmd

import (
	"context"
	"errors"
	"fmt"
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

func captureRetirementWithin(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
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
match the CDN entry. Keep custom environments, and processes with RUNOS_API_URL or CONSOLE_URL set to any value.
Use one deadline for retired-environment detection and cleanup. If the catalog times out before
retirement is confirmed, sign-in continues with the configured environment.

URLs, label and issuer come from the CDN default. Keep the recorded roid sign-in until local
cleanup completes. Clear all other saved credentials for the retired environment. Report the
environment change on stderr and through a JSON notice event.

This runs at sign-in only. A command start would put a network read, a config write and a session
end in front of every command, including the root-only VPN ones that must not do either.
*/
func moveOffRetiredEnvironment(cmd *cobra.Command, cfg *config.Config, report signInReporter) (bool, error) {
	if urlVariableSet() {
		return false, nil
	}
	env := cfg.GetEnv()
	switch {
	case env == retiredEnvironment:
	case env == config.EnvCustom && couldBeCDNEntry(cfg):
	default:
		return false, nil
	}
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, endSignInWait)
	defer cancel()
	// Select the recorded sign-in before the catalog read can overlap a replacement.
	before := cfg.Clone()
	finish, cleanupErr := captureRetirementWithin(ctx, &before)
	if cleanupErr != nil && (ctx.Err() != nil || env == retiredEnvironment) {
		return false, retiredEnvironmentCaptureError(ctx, &before, cleanupErr)
	}
	rc, err := cdnConfig(ctx)
	if deadlineErr := ctx.Err(); deadlineErr != nil {
		confirmed := env == retiredEnvironment || rc != nil && onRetiredEntry(&before, rc)
		if parent.Err() != nil || confirmed {
			return false, retiredEnvironmentMoveError(deadlineErr)
		}
		return false, nil
	}
	if err != nil || rc == nil {
		return false, nil
	}
	target, ok := rc.Environments[rc.Default]
	if !ok || rc.Default == retiredEnvironment {
		return false, nil
	}
	if env == config.EnvCustom && !onRetiredEntry(&before, rc) {
		return false, nil
	}
	if cleanupErr != nil {
		return false, retiredEnvironmentCaptureError(ctx, &before, cleanupErr)
	}

	moveTo := func(current *config.Config) {
		current.ApplyEnvironment(rc.Default, target.Domains.Console, target.Domains.APIURL())
		if err := current.ApplyEnvironmentAuth(target.Auth); err != nil {
			current.AuthIssuer = ""
		}
	}
	// Ask the gate about the new profile while the saved one and its sign-in are still
	// there. A catalog entry with URLs of two environments changes nothing.
	candidate := before.Clone()
	moveTo(&candidate)
	if mm := config.CheckEnvironmentConsistency(&candidate, config.ConsistencyFull); mm != nil {
		mm.Fix = "try again later; the RunOS catalog is wrong, and this profile was not changed"
		return false, mm
	}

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
		moveTo(current)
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
	retired := cfg.Clone()
	return true, reportRetiredSignOut(ctx, cmd, &retired, endSignInWithin(ctx, cfg, finish))
}

func retiredEnvironmentCaptureError(ctx context.Context, before *config.Config, err error) error {
	if !errors.Is(err, roidauth.ErrCredentialGenerationMismatch) {
		return retiredEnvironmentMoveError(err)
	}
	return retiredSignInRecovery(ctx, before, "could not move off the retired environment", err)
}

func reportRetiredSignOut(ctx context.Context, cmd *cobra.Command, retired *config.Config, err error) error {
	var result *roidauth.LogoutError
	if err == nil || errors.As(err, &result) && result.Local == nil {
		return reportRoidSignOut(cmd, err)
	}
	return retiredSignInRecovery(ctx, retired, "sign-out is incomplete", err)
}

func retiredSignInRecovery(ctx context.Context, before *config.Config, message string, err error) error {
	if ctx.Err() != nil || before.Roid == nil || before.Roid.Generation == "" {
		return retryRetiredSignIn(message, err)
	}
	// Wait for an in-flight publication before deciding whether logout is safe to suggest.
	saved := before.Clone()
	if _, readErr := saved.UpdateLocalContext(ctx, func(*config.Config) bool { return false }); readErr != nil {
		return retryRetiredSignIn(message, errors.Join(err, readErr))
	}
	if !before.MatchesRoidSignIn(&saved) || before.AuthIssuer != saved.AuthIssuer || before.GetEnv() != saved.GetEnv() {
		return retryRetiredSignIn("the saved sign-in changed during retirement", err)
	}
	if ctx.Err() != nil {
		return retryRetiredSignIn(message, err)
	}
	return fmt.Errorf("%s. Run 'runos logout', then 'runos login': %w", message, err)
}

func retiredEnvironmentMoveError(err error) error {
	return retryRetiredSignIn("could not move off the retired environment", err)
}

func retryRetiredSignIn(message string, err error) error {
	return fmt.Errorf("%s. Run 'runos login' again to retry: %w", message, err)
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
