package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
	"golang.org/x/term"
)

// preDeployCodeDriftCheck refuses to deploy when the server has had
// CLI deploys after the cliUploadID recorded in the per-app sidecar
// file. The sidecar is written by `apps pull --code` and by every
// successful deploy, so its presence means "this directory was based
// on archive X". If newer archives exist on the server, deploying
// would overwrite whatever those archives shipped (most likely a
// teammate's deploy or a console-side push) with this directory's
// source.
//
// No sidecar = no baseline = skip silently. The check costs one API
// read (the archive list, from src). Pass force=true to bypass.
//
// This gate is fail-closed: if the archive listing API errors, we
// refuse the deploy. The deploy itself does NOT recheck for upstream
// archives, so a fail-open here would silently let through the very
// thing this gate exists to prevent (overwriting a teammate's deploy).
// Pass --force to deploy anyway when the API is genuinely unavailable.
func preDeployCodeDriftCheck(src apps.CliArchiveLister, cid, configPath string, force, jsonOutput bool) error {
	// Issue 86: under --json the drift refusal report must not pollute
	// stdout (CI consumers pipe stdout into jq). Redirect os.Stdout to
	// os.Stderr for the duration so every existing fmt.Print* call here
	// lands on stderr; the JSON error envelope still goes to stdout via
	// the runDeploy defer'd emitJSONError path.
	if jsonOutput {
		origStdout := os.Stdout
		os.Stdout = os.Stderr
		defer func() { os.Stdout = origStdout }()
	}
	localApp, err := apps.LoadLocalApp(configPath)
	if err != nil || localApp.ID == "" {
		// Yaml unparseable or fresh: same fail-open behaviour as
		// preDeployDriftCheck (no baseline to compare against).
		return nil
	}

	status, err := apps.ComputeCodeVersionStatus(src, cid, localApp.ID, filepath.Dir(configPath))
	if err != nil {
		if force {
			// Finding 1447: --force makes this branch fail-open, the
			// same shape as the other warning-only preflight reads.
			fmt.Fprintf(os.Stderr, "Warning: pre-deploy code drift check failed: %v\n", err)
			fmt.Fprintln(os.Stderr, "--force was passed, proceeding with deploy.")
			return nil
		}
		return fmt.Errorf("pre-deploy code drift check failed: %w (pass --force to deploy without checking)", err)
	}
	if status == nil {
		// No baseline (config-only pull or pre-sidecar yaml).
		return nil
	}
	if !status.RecordedFound {
		// The recorded source version isn't in the server's archive
		// list. This is the easiest way to bypass the drift gate (hand
		// edit `.source-version` to garbage and the gate goes silent),
		// so refuse the deploy and require explicit `--force` consent.
		// Pre-fix: silently skipped, which made the gate trivially
		// circumventable.
		if force {
			fmt.Fprintf(os.Stderr, "Warning: recorded source version %s isn't in the server's archive list; --force passed, deploying anyway.\n", status.Recorded)
			return nil
		}
		fmt.Printf("\n%s: recorded source version %s isn't in the server's archive list (purged or never persisted).\n", localApp.App, status.Recorded)
		fmt.Println("This usually means the local .source-version file was hand-edited or the archive was deleted server-side.")
		fmt.Printf("Inspect:       runos apps list-previous-uploads %s\n", configPath)
		fmt.Printf("Reconcile:     runos apps pull %s --code --force\n", configPath)
		fmt.Printf("Deploy anyway: runos deploy --force\n")
		return fmt.Errorf("recorded source version not on server; pass --force to deploy local source as a new archive")
	}
	if !status.IsStale() {
		return nil
	}

	if force {
		fmt.Fprintf(os.Stderr, "Warning: %d newer deploy(s) on the server since last pull, but --force was passed.\n", status.NewerCount)
		return nil
	}

	fmt.Printf("\n%s, %d newer deploy(s) on the server since this directory was last refreshed (cliUploadID %s):\n", localApp.App, status.NewerCount, status.Recorded)
	for _, a := range status.NewerArchives {
		fmt.Printf("  %s  %s\n", a.PushTime, a.CliUploadID)
	}
	fmt.Println()
	fmt.Println("Deploying now would replace whatever those deploys shipped with the source in this directory.")
	fmt.Printf("Reconcile:     runos apps pull %s --code --force\n", configPath)
	fmt.Printf("Inspect:       runos apps list-previous-uploads %s\n", configPath)
	fmt.Printf("Deploy anyway: runos deploy --force\n")
	return fmt.Errorf("upstream code drift detected; pass --force to deploy anyway")
}

// comparableFqdn is a domain name as the server compares it. Only for a
// comparison: runos.yaml and the request keep the name as it was written.
func comparableFqdn(fqdn string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
}

// preDeployDomainRemovalGate reads this app's custom-domain names from
// deploy-state's domains, diffs them against the local yaml's declared
// fqdns, and surfaces a destructive-removal warning when any server-side
// domain is about to be removed by this deploy. Story 490: the gate
// makes no account-wide read and applies no client filter; only the 404
// fallback reads the account list and filters it.
//
// I2-4e regression target (TEST_LOG.md): conductor's reconciler treats
// omit as delete (consistent with omit-equals-clear elsewhere), so
// dropping a `domain:` line or a `servicePortMappings[].domains[]`
// entry silently removes the mapping AND its DNS record on next
// deploy. The previous CLI gave no warning.
//
// I2-4e' refinement: the WARNING block ALWAYS prints when a removal is
// detected, regardless of `--force` / `--yes` / non-tty. Only the
// interactive y/N prompt is conditional. Earlier the gate auto-
// skipped entirely under `--force`, but the upstream drift gate
// already funnels users to `--force` for any local-vs-server
// divergence, so the warning never surfaced in practice. Now the
// destructive-action signal is in the build log no matter how the
// deploy was invoked.
//
// A current server keeps the domains that the yaml says nothing about, for
// a deploy from a repository (vcs, FCR 3963) and for an upload (FCR 3972).
// The gate leaves them out only when the server says that it keeps them for
// this kind of deploy. An older server removes them on an upload. For a
// repository it may remove them, so the gate says that (FCR 3968).
//
// Skip semantics for the prompt:
//   - --force: warning prints, proceeds without prompt
//   - --yes: warning prints, proceeds without prompt
//   - stdin not a TTY (CI, piped input): warning prints, proceeds
//   - otherwise: warning prints, prompts y/N, anything other than
//     y/yes aborts
//
// Best-effort fetch: a failure to read the names warns and
// proceeds. Refusing the deploy because a read endpoint hiccupped
// would be worse than the prior status quo (no warning at all).
//
// Returns nil to proceed; a non-nil error aborts the deploy (only
// possible when the interactive prompt is reached and the user answers
// no).
func preDeployDomainRemovalGate(src *deployStatePhase, c *deploy.DeployConfig, vcs, force, skipPrompt bool) error {
	if c == nil || c.ID == "" {
		return nil
	}
	serverDomains, err := src.appDomains(c.ID)
	if err != nil {
		// Finding 1435: a 401/403 here has the same "which flag fixes
		// this" problem as the code-drift gate's fail-closed refusal,
		// even though this gate itself is fail-open (a warning, not a
		// hard stop) -- the credential still can't make this read.
		fmt.Fprintf(os.Stderr, "Warning: domain-removal gate skipped (fetch failed: %v)\n", err)
		return nil
	}
	if len(serverDomains) == 0 {
		return nil
	}
	local := make(map[string]struct{})
	for _, fqdn := range deploy.LocalDomainFqdns(c) {
		local[comparableFqdn(fqdn)] = struct{}{}
	}
	var removals, possible []string
	for _, d := range serverDomains {
		if _, kept := local[comparableFqdn(d.Fqdn)]; kept {
			continue
		}
		unsaid := c.SaysNothingAboutDomain(d.Port)
		switch {
		case unsaid && src.keepsUnstatedDomains(c.ID, vcs):
		case unsaid && vcs:
			possible = append(possible, d.Fqdn)
		default:
			removals = append(removals, d.Fqdn)
		}
	}
	if len(removals)+len(possible) == 0 {
		return nil
	}

	// Always surface the warning. Skipping the prompt does not skip
	// the destructive-action signal (I2-4e' fix).
	if len(removals) > 0 {
		fmt.Fprintln(os.Stderr, "WARNING: this deploy will REMOVE the following custom domain(s) attached to the app:")
		for _, fqdn := range removals {
			fmt.Fprintf(os.Stderr, "  - %s\n", fqdn)
		}
		fmt.Fprintln(os.Stderr)
	}
	if len(possible) > 0 {
		fmt.Fprintln(os.Stderr, "WARNING: this deploy may REMOVE the following custom domain(s) attached to the app:")
		for _, fqdn := range possible {
			fmt.Fprintf(os.Stderr, "  - %s\n", fqdn)
		}
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "runos.yaml says nothing about them, and this server does not report that it keeps such domains.")
	}
	fmt.Fprintln(os.Stderr, "Removal also drops any provider-managed DNS record (Cloudflare, etc.).")
	fmt.Fprintln(os.Stderr, "To keep these domains, cancel and add them back to runos.yaml's `domain:` or")
	fmt.Fprintln(os.Stderr, "`servicePortMappings[].domains[]` before redeploying.")
	if vcs {
		fmt.Fprintln(os.Stderr, "This check read the runos.yaml in this directory. The deploy reads the one in the commit.")
	}

	if force || skipPrompt {
		fmt.Fprintln(os.Stderr)
		switch {
		case force:
			fmt.Fprintln(os.Stderr, "--force passed; proceeding without prompt.")
		case skipPrompt:
			fmt.Fprintln(os.Stderr, "--yes passed; proceeding without prompt.")
		}
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "stdin is not a terminal (CI / piped input); proceeding without prompt.")
		return nil
	}
	ok, err := confirm("\nProceed with removal? [y/N] ")
	if err != nil {
		return fmt.Errorf("read confirmation: %w", err)
	}
	if !ok {
		return fmt.Errorf("deploy cancelled to preserve custom domain(s)")
	}
	return nil
}
