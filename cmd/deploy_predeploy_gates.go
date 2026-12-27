package cmd

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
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
// With --yes and without a TTY it aborts when the removal looks like a
// mistake: the app or a port has no domain afterwards, or an entry of a list
// has no value (FCR 4296). A template whose variable is empty writes both.
//
// When the names cannot be read, domainsUnread decides (FCR 4067).
//
// Returns nil to proceed; a non-nil error aborts the deploy: the names
// could not be read, or the user answered no.
func preDeployDomainRemovalGate(src *deployStatePhase, c *deploy.DeployConfig, vcs, force, skipPrompt bool) error {
	if c == nil || c.ID == "" {
		return nil
	}
	serverDomains, err := src.appDomains(c.ID)
	if err != nil {
		return domainsUnread(src, c, vcs, force, err)
	}
	if len(serverDomains) == 0 {
		return nil
	}
	local := make(map[string]struct{})
	for _, fqdn := range deploy.LocalDomainFqdns(c) {
		local[comparableFqdn(fqdn)] = struct{}{}
	}
	var removals, possible []string
	doubt := ""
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
			if !c.NamesDomainAt(d.Port) {
				doubt = "the app, or a port of it, is then without a custom domain"
			}
		}
	}
	if len(removals)+len(possible) == 0 {
		return nil
	}
	if doubt == "" && len(removals) > 0 && c.DomainWithoutValue() {
		doubt = "an entry of the domain list in runos.yaml has no value"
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

	return askRemoval("custom domain(s)", removals, doubt, force, skipPrompt)
}

// askRemoval asks whether the deploy may remove what the warning above it
// named. --force, --yes and a stdin that is not a terminal go on without the
// question. The answer no is an error that ends the deploy.
//
// doubt says why the removal of names can be a mistake in runos.yaml, or is "".
// With a doubt only a person who says yes, or --force, lets the deploy go on.
func askRemoval(what string, names []string, doubt string, force, skipPrompt bool) error {
	if doubt != "" && !force && (skipPrompt || !stdinIsTerminal()) {
		return fmt.Errorf("this deploy removes the %s %s, and %s.\n"+
			"Nobody was asked, so it stopped; nothing changed.\n"+
			"A variable without a value in a template can cause this. Name in runos.yaml what the app keeps, or leave the line out.\n"+
			"--force deploys and removes them; --yes does not", what, strings.Join(names, ", "), doubt)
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
	if !stdinIsTerminal() {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "stdin is not a terminal (CI / piped input); proceeding without prompt.")
		return nil
	}
	ok, err := confirm("\nProceed with removal? [y/N] ")
	if err != nil {
		return fmt.Errorf("read confirmation: %w", err)
	}
	if !ok {
		return fmt.Errorf("deploy cancelled to keep the %s; nothing changed", what)
	}
	return nil
}

// preDeployNodeTagGate names the node tags of the app that this deploy removes,
// and asks, as preDeployDomainRemovalGate does for a custom domain (FCR 4107).
// The server stores the list of runos.yaml as the whole set, so a tag that
// somebody added there goes when the list does not have it. Without a list it
// keeps the tags when it says so (FCR 4108), and an older server clears them
// all. An upload with no list mostly stops at the drift gate before this, on an
// older server; a deploy from a repository (vcs) has no drift gate.
//
// A dry run names the tags and does not ask, because the server's change list
// says only that the tags change. When the tags cannot be read, the deploy is
// refused unless --force is given.
func preDeployNodeTagGate(src *deployStatePhase, c *deploy.DeployConfig, vcs, dryRun, force, skipPrompt bool) error {
	if c == nil || c.ID == "" {
		return nil
	}
	if c.NodeAffinityTags == nil && src.keepsUnstatedNodeTags(c.ID) {
		return nil
	}
	serverTags, err := src.nodeTags(c.ID)
	if status, _ := apiErrorStatusCode(err); status == http.StatusNotFound {
		return nil // no such app, so no tags; the deploy itself says it
	}
	if err != nil {
		if force {
			fmt.Fprintf(os.Stderr, "Warning: node-tag check skipped (fetch failed: %v)\n", err)
			fmt.Fprintln(os.Stderr, "--force was passed, proceeding with deploy. It may remove node tags that are not named here.")
			return nil
		}
		return fmt.Errorf("cannot read which node tags the app has: %w\n"+
			"This deploy may remove some of them, so it stopped; nothing changed.\n"+
			"Run it again when the read works. --force deploys without this check; --yes does not", err)
	}
	gone := c.NodeTagsThatGo(serverTags)
	if len(gone) == 0 {
		return nil
	}

	fmt.Fprintln(os.Stderr, "WARNING: this deploy will REMOVE the following node tag(s) from the app:")
	for _, tag := range gone {
		fmt.Fprintf(os.Stderr, "  - %s\n", tag)
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "The app can then run on nodes that do not have them.")
	fmt.Fprintln(os.Stderr, "To keep these tags, cancel and add them back to runos.yaml's `nodeAffinityTags:`")
	fmt.Fprintln(os.Stderr, "before redeploying.")
	if vcs {
		fmt.Fprintln(os.Stderr, "This check read the runos.yaml in this directory. The deploy reads the one in the commit.")
	}
	if dryRun {
		return nil
	}
	doubt := ""
	if len(c.NodeAffinityTags) == 0 {
		doubt = "the app is then without a node tag"
	} else if c.NodeTagWithoutValue() {
		doubt = "an entry of nodeAffinityTags in runos.yaml has no value"
	}
	return askRemoval("node tag(s)", gone, doubt, force, skipPrompt)
}

// domainsUnread decides about a deploy when the CLI could not read which
// custom domains the app has, so it can not name the ones that go. It refuses,
// also in CI and with --yes: a short fault of the server must not turn a deploy
// that has to ask into one that removes domains. Two deploys go on: one whose
// yaml says nothing about domains, on a server that says that it keeps those,
// and one with --force.
func domainsUnread(src *deployStatePhase, c *deploy.DeployConfig, vcs, force bool, readErr error) error {
	if !c.StatesDomains() && src.keepsUnstatedDomains(c.ID, vcs) {
		return nil
	}
	if force {
		fmt.Fprintf(os.Stderr, "Warning: domain-removal gate skipped (fetch failed: %v)\n", readErr)
		fmt.Fprintln(os.Stderr, "--force was passed, proceeding with deploy. It may remove custom domains that are not named here.")
		return nil
	}
	without := "this check and the drift checks"
	if vcs {
		without = "this check"
	}
	return fmt.Errorf("cannot read which custom domains the app has: %w\n"+
		"This deploy may remove some of them, so it stopped; nothing changed.\n"+
		"Run it again when the read works. --force deploys without %s; --yes does not", readErr, without)
}
