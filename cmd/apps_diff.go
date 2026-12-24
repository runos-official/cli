package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var appsDiffCmd = &cobra.Command{
	Use:   "diff [yaml-file]",
	Short: "Show drift between local synced config and the cluster",
	Long: `Compare a local yaml manifest + the files it references (env, secret
files, overrides) against the current server state. Nothing is written.

Exit codes (CI-gate friendly):
  0 = no surfaced drift. Includes scenarios where the diff layer
      already absorbed a "waiver" upstream: platform-injected secret
      env names (DATABASE_URL, REDIS_*) are filtered before the env
      comparison, comment-only env edits are not drift, etc., so a
      report that visibly differs from a naive yaml-bytes diff but
      has no actionable user-side delta exits 0. Custom domains that
      runos.yaml does not mention and that a deploy keeps are named in
      a note.
  1 = the diff itself errored (auth failure, network, parse problem)
  2 = drift the user should reconcile or push: yaml field values
      disagree, server has user-set fields local doesn't have, env
      keys the user authored differ in either direction, secret-file
      or override delta, or local source that differs from the archive
      the last runos deploy from this directory uploaded.

Local source is compared through a content fingerprint that runos deploy
records beside the source-version sidecar. With no fingerprint for the
recorded upload (an older CLI deployed, or apps pull --code moved the
anchor), the code section compares only the upload anchor and says so.

If no yaml file is passed, diff scans the current directory for a unique
runos*.yaml that parses as a pulled-app manifest (so "cd into the per-app
dir, run runos apps diff" works with no arguments). Zero or multiple
matches produce a directly-actionable error.

The yaml file is the manifest. Diff reads the cid + id + aid from inside
it. Pass --cid (or set a default) only if you want to assert a specific
cluster, it's cross-checked against the yaml's cid: field and any
mismatch refuses the diff so you can't compare a yaml against the wrong
cluster.

Examples:
  cd runos.mycluster3.appid4 && runos apps diff                   # auto-detect
  runos apps diff runos.mycluster3.appid4/runos.yaml              # explicit path
  runos apps diff <yaml> --json                            # machine-readable
  runos apps diff <yaml> --show-secrets                    # decoded diff for drifted secrets`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE:         runAppsDiff,
}

func init() {
	appsDiffCmd.Flags().String("cid", "", "cluster ID (optional; defaults to the yaml's cid: field, cross-checked against the yaml when set)")
	appsDiffCmd.Flags().Bool("show-secrets", false, "also print decoded content diff for drifted secret files (sensitive)")
	appsDiffCmd.Flags().BoolP("json", "j", false, "emit diff report as JSON")
	appsDiffCmd.Flags().Bool("redact-secrets", false, "replace env values in the env section's unified diff with <redacted> markers (used by the MCP wrapper to keep secrets out of LLM context)")
}

func runAppsDiff(cmd *cobra.Command, args []string) error {
	jsonOutput, _ := cmd.Flags().GetBool("json")
	// errReturn routes errors through the JSON envelope when --json is
	// set so CI pipelines parsing stdout don't have to special-case
	// the failure path (I4-G).
	errReturn := func(err error) error {
		if jsonOutput {
			return emitJSONError(cmd, err)
		}
		return err
	}

	ctx, err := prepareAppsCmd(cmd)
	if err != nil {
		return errReturn(err)
	}

	yamlPath, err := resolveYamlArg(args, "diff")
	if err != nil {
		return errReturn(err)
	}

	localApp, err := apps.LoadLocalApp(yamlPath)
	if err != nil {
		if os.IsNotExist(err) {
			originalArg := ""
			if len(args) > 0 {
				originalArg = args[0]
			}
			return errReturn(appsYamlNotFoundError(originalArg, yamlPath))
		}
		return errReturn(fmt.Errorf("read yaml: %w", err))
	}
	if localApp.ID == "" || localApp.CID == "" || localApp.AID == "" {
		return errReturn(fmt.Errorf("yaml at %q is missing id/cid/aid, pull again to refresh", yamlPath))
	}
	if err := ctx.bindToYAML(localApp.CID); err != nil {
		return errReturn(err)
	}

	svc := ctx.svc

	stateSvc := deploy.NewService(ctx.cfg.GetAPIURL(), ctx.token, ctx.cid, ctx.cfg.AccountID)
	report, err := buildAppsDiff(svc, stateSvc, localApp, yamlPath)
	if err != nil {
		return errReturn(err)
	}
	// FCR 168: compare the local tree, not only the upload anchor. Only
	// apps diff pays for this; the deploy gate is about to upload anyway.
	apps.CompareLocalSource(report.Code, filepath.Dir(yamlPath), localApp.SourceDir, localApp.CID, localApp.ID)

	showSecrets, _ := cmd.Flags().GetBool("show-secrets")
	if showSecrets && report.SecretFiles.Status != apps.StatusInSync {
		if err := apps.EnrichSecretFileDiffsWithContent(svc, localApp.ID, &report.SecretFiles); err != nil {
			return errReturn(fmt.Errorf("fetch secret content: %w", err))
		}
	}

	// I4-H: a piped/redirected stdout (CI pipelines, log capture, MCP
	// shell-out) is functionally the same context as the documented
	// MCP surface — output flows somewhere persistent — so the safer
	// default there is to redact. shouldAutoRedact encodes the
	// decision in pure logic for testability; the caller injects the
	// TTY signal so tests don't need to mock fd state.
	redact, _ := cmd.Flags().GetBool("redact-secrets")
	stdoutIsTTY := term.IsTerminal(int(os.Stdout.Fd()))
	if shouldAutoRedact(redact, showSecrets, stdoutIsTTY) {
		redact = true
	}
	// Mutually exclusive: --show-secrets is a deliberate user opt-in;
	// --redact-secrets is the MCP-driven safe default. If both are set
	// the redaction wins (we never want to leak values into an LLM
	// context just because the wrapper happened to also set show-secrets).
	if redact {
		// Only the secret env section is sensitive. Plain env vars are
		// committed to VCS by definition, so they never get redacted.
		if report.SecretEnv.UnifiedDiff != "" {
			report.SecretEnv.UnifiedDiff = apps.RedactEnvUnifiedDiff(report.SecretEnv.UnifiedDiff)
		}
		// Secret-file content can only land in the report via
		// --show-secrets above; if --redact-secrets is set we strip it
		// out here as a belt-and-suspenders.
		for i := range report.SecretFiles.Entries {
			report.SecretFiles.Entries[i].UnifiedDiff = ""
		}
	}

	if jsonOutput {
		if err := emitJSON(report); err != nil {
			return err
		}
	} else {
		fmt.Printf("Comparing %s (%s) against cluster %s\n", report.AppName, report.AppID, report.CID)
		printDiffReport(report)
		fmt.Println()
		fmt.Println(driftSummaryLine(report))
	}

	if report.HasDrift() {
		// Distinct exit code for "drift detected" vs "tool errored". CI
		// gates pass for any non-zero exit so the gating contract is
		// preserved; the MCP wrapper specifically detects exit code 2 and
		// returns the (already-printed) JSON output as a successful tool
		// result instead of a red error block. Going through os.Exit
		// directly bypasses Cobra's RunE-error → exit-1 path, which is
		// the simplest way to reach the apiserver-friendly code without
		// teaching main() about a sentinel error type.
		os.Exit(2)
	}
	return nil
}

// buildAppsDiff is the report of apps diff. It must not contradict the deploy:
// custom domains and node tags that runos.yaml says nothing about, and that the
// server keeps, are named in a note and are not drift (FCR 4036, FCR 4108). An
// empty list stays drift, because a deploy removes them. When the server does
// not say that it keeps them, or the credential may not ask, they are drift, as
// before.
func buildAppsDiff(svc apps.DiffSource, stateSvc *deploy.Service, localApp *apps.PulledApp, yamlPath string) (*apps.DiffReport, error) {
	capabilities := sync.OnceValue(func() deploy.DeployCapabilities {
		state, err := stateSvc.GetDeployState(localApp.ID)
		if isAPINotFound(err) {
			return deploy.DeployCapabilities{} // a server from before deploy-state
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Note: could not read whether this server keeps the custom domains and node tags that runos.yaml does not mention (%v); they are shown as drift.\n", err)
			return deploy.DeployCapabilities{}
		}
		return state.Capabilities
	})
	kept := apps.KeptDomains{
		ServerKeeps: func() bool {
			if localApp.DeployType == "vcs" {
				return capabilities().DomainsPreserved
			}
			return capabilities().DomainsPreservedOnUpload
		},
		ServerKeepsTags: func() bool { return capabilities().NodeTagsPreserved },
	}
	if c, err := deploy.LoadConfig(yamlPath); err == nil {
		kept.Yaml = c
	}
	return apps.BuildDiffReportKeepingDomains(svc, localApp, yamlPath, stateSvc.AID(), stateSvc.CID(), kept)
}

// shouldAutoRedact returns true when secret values in the diff
// section should be replaced with `<redacted>` markers, given the
// state of the redaction-related flags and whether stdout is going
// to an interactive terminal.
//
// I4-H rule:
//   - explicit `--redact-secrets` always wins (the MCP wrapper passes it).
//   - explicit `--show-secrets` always wins the other way; the user
//     opted in to plain output.
//   - otherwise, auto-engage redaction when stdout is NOT a TTY.
//     Pipes / redirects / CI runners are functionally the same
//     persistent context the MCP path already redacts for, so
//     plain values would land in build logs by default.
//   - at an interactive terminal with neither flag set, plain values
//     stay readable (CLAUDE.md "secrets allowed at the CLI surface").
//
// Pure helper so the decision tree is testable without spawning a
// real cobra command + faking stdout fd state.
func shouldAutoRedact(explicitRedact, explicitShow, stdoutIsTTY bool) bool {
	if explicitRedact {
		return true
	}
	if explicitShow {
		return false
	}
	return !stdoutIsTTY
}

// sectionRuleWidth is the total visual width of a section-divider line.
// Box-drawing runes render at 1 column each, so rune count == column count.
const sectionRuleWidth = 64

// printDiffReport renders only the sections that have something
// noteworthy. Sections that are entirely in-sync collapse into a single
// trailing line ("In sync: yaml, env, ..."). Per-entry sections only show
// drifted / missing entries; the remaining in-sync entries are summarized
// as a small "+ N in sync" footer.
//
// Callers are responsible for any context lead-in (e.g. "Comparing X
// against cluster Y") and trailer (e.g. "Drift detected.").
func printDiffReport(r *apps.DiffReport) {
	for _, note := range r.Notes {
		fmt.Println()
		fmt.Printf("Note: %s\n", note)
	}

	var inSync []string

	if r.YAML.Status == apps.StatusInSync {
		inSync = append(inSync, "yaml")
	} else {
		printSection("yaml", r.YAML)
	}
	switch {
	case !r.SecretValuesCompared:
		printSecretEnvNamesSection(r.SecretEnv)
	case r.SecretEnv.Status == apps.StatusInSync:
		inSync = append(inSync, "secretEnv")
	default:
		printSection("secretEnv", r.SecretEnv)
	}
	if r.Env.Status == apps.StatusInSync {
		inSync = append(inSync, "env")
	} else {
		printSection("env", r.Env)
	}
	if r.SecretFiles.Status == apps.StatusInSync {
		// I10-J: the bare "secretFiles" label was ambiguous when the
		// yaml-drift section also references secretFiles entries (the
		// yaml carries declared metadata; this section is the actual
		// file content). Qualify to "secretFiles content" so the user
		// reads it as "the bytes on disk match the server", distinct
		// from any metadata drift surfaced in the yaml section above.
		inSync = append(inSync, "secretFiles content")
	} else {
		printSecretFilesSection(r.SecretFiles)
	}
	if r.Overrides.Status == apps.StatusInSync {
		inSync = append(inSync, "overrides")
	} else {
		printOverridesSection(r.Overrides)
	}

	switch {
	case r.Code == nil:
		// No baseline; don't add to either bucket, we have no opinion.
	case r.Code.IsStale(), !r.Code.RecordedFound, r.Code.LocalChanged():
		printCodeSection(r.Code)
	case r.Code.LocalSource == apps.LocalSourceUnchanged:
		inSync = append(inSync, "code")
	default:
		// FCR 168: only the upload anchor was compared. Say so, so the
		// label is not read as a local-versus-deployed file comparison.
		inSync = append(inSync, "code upload anchor (local source not compared)")
	}

	if len(inSync) > 0 {
		fmt.Println()
		fmt.Printf("In sync: %s\n", strings.Join(inSync, ", "))
	}
}

// driftSummaryLine is the last line of apps diff. A bare "No drift." is
// printed only when every section, local source and secret values
// included, was compared.
func driftSummaryLine(r *apps.DiffReport) string {
	if r.HasDrift() {
		return "Drift detected."
	}
	var notCompared []string
	if !r.SecretValuesCompared {
		notCompared = append(notCompared, secretValuesNotComparedSentence)
	}
	if r.Code != nil && r.Code.LocalSource != apps.LocalSourceUnchanged {
		notCompared = append(notCompared, "Local source was not compared: the next runos deploy from this directory records a fingerprint.")
	}
	if len(notCompared) == 0 {
		return "No drift."
	}
	return "No drift in compared sections. " + strings.Join(notCompared, " ")
}

// printCodeSection renders the source-version status. Only called when
// there's something noteworthy to report: stale, anchor-missing, or local
// source changed since the last deploy from this directory.
func printCodeSection(c *apps.CodeVersionStatus) {
	fmt.Println()
	switch {
	case !c.RecordedFound:
		fmt.Println(sectionRule("code", "anchor missing"))
		fmt.Printf("  recorded: %s (not in server's archive list, purged or never persisted)\n", c.Recorded)
		if c.Latest != "" {
			fmt.Printf("  latest:   %s\n", c.Latest)
		}
	case c.IsStale():
		fmt.Println(sectionRule("code", fmt.Sprintf("%d newer", c.NewerCount)))
		fmt.Printf("  recorded: %s\n", c.Recorded)
		fmt.Printf("  latest:   %s\n", c.Latest)
		fmt.Println()
		for _, a := range c.NewerArchives {
			fmt.Printf("  + %s  %s\n", a.PushTime, a.CliUploadID)
		}
		fmt.Println()
		fmt.Println("  (run 'runos apps pull <yaml> --code --force' to refresh local source)")
	case c.LocalChanged():
		fmt.Println(sectionRule("code", "local changes"))
		fmt.Printf("  local source differs from the archive uploaded as %s\n", c.Recorded)
		fmt.Println("  (run 'runos deploy' to ship it)")
	}
}

// printSection renders one of the simple (yaml / env) sections: a header
// rule, optionally the path and a unified diff body, then a blank spacer.
// Only called when status is not in_sync.
func printSection(name string, s apps.SectionDiff) {
	fmt.Println()
	fmt.Println(sectionRule(name, statusLabel(s.Status)))

	switch s.Status {
	case apps.StatusLocalMissing:
		if s.Path != "" {
			fmt.Printf("  %s\n", s.Path)
		}
		fmt.Println("  (local file missing)")
	case apps.StatusDrift:
		if s.Path != "" {
			fmt.Printf("  %s\n", s.Path)
		}
		if s.UnifiedDiff != "" {
			fmt.Println()
			printIndented(trimTrailingBlankLines(s.UnifiedDiff), "  ")
		}
	}
}

// printSecretFilesSection renders only drifted / missing entries; in-sync
// entries are rolled up into a "+ N in sync" footer. When an entry was
// enriched via --show-secrets the decoded unified diff is printed below
// the per-file line. Only called when the section's aggregate status
// isn't in_sync.
func printSecretFilesSection(s apps.SecretFilesDiff) {
	fmt.Println()
	fmt.Println(sectionRule("secretFiles", statusLabel(s.Status)))
	inSync := 0
	hasContent := false
	for _, e := range s.Entries {
		switch e.Status {
		case apps.StatusInSync:
			inSync++
		case apps.StatusDrift:
			fmt.Printf("  %-30s drift  (server md5: %s, local md5: %s)\n", e.Filename, e.ServerMd5, e.LocalMd5)
		case apps.StatusLocalMissing:
			fmt.Printf("  %-30s missing locally\n", e.Filename)
		}
		if e.UnifiedDiff != "" {
			hasContent = true
			fmt.Println()
			printIndented(trimTrailingBlankLines(e.UnifiedDiff), "    ")
			fmt.Println()
		}
	}
	if inSync > 0 {
		fmt.Printf("  + %s in sync\n", plural(inSync, "other", "others"))
	}
	if !hasContent {
		// Tell the user how to actually see the content diff. Only print
		// the hint when the section drifted but no entry carried a body.
		fmt.Println("  (re-run with --show-secrets to print decoded content diff)")
	}
}

// printOverridesSection mirrors printSecretFilesSection, but unlike
// secret files, override bodies are non-sensitive YAML, so the unified
// diff is always rendered inline (no opt-in flag).
func printOverridesSection(s apps.OverridesDiff) {
	fmt.Println()
	fmt.Println(sectionRule("overrides", statusLabel(s.Status)))
	inSync := 0
	for _, e := range s.Entries {
		label := overrideLabel(e)
		switch e.Status {
		case apps.StatusInSync:
			inSync++
		case apps.StatusDrift:
			fmt.Printf("  %-30s drift  (server md5: %s, local md5: %s)\n", label, e.ServerMd5, e.LocalMd5)
		case apps.StatusLocalMissing:
			fmt.Printf("  %-30s missing locally\n", label)
		}
		if e.UnifiedDiff != "" {
			fmt.Println()
			printIndented(trimTrailingBlankLines(e.UnifiedDiff), "    ")
			fmt.Println()
		}
	}
	if inSync > 0 {
		fmt.Printf("  + %s in sync\n", plural(inSync, "other", "others"))
	}
}

func overrideLabel(e apps.OverrideDiff) string {
	if e.Name == "" {
		return e.ID
	}
	return e.Name
}

// sectionRule builds a line of the form "─ <name> · <status> ───────…"
// padded out to sectionRuleWidth.
func sectionRule(name, status string) string {
	title := fmt.Sprintf("─ %s · %s ", name, status)
	pad := sectionRuleWidth - utf8.RuneCountInString(title)
	if pad < 0 {
		pad = 0
	}
	return title + strings.Repeat("─", pad)
}

func statusLabel(s apps.DiffStatus) string {
	switch s {
	case apps.StatusInSync:
		return "in sync"
	case apps.StatusDrift:
		return "drift"
	case apps.StatusLocalMissing:
		return "local missing"
	case apps.StatusKeysMatch:
		return "keys match"
	case apps.StatusNamesUnavailable:
		return "names unavailable"
	}
	return string(s)
}

// trimTrailingBlankLines removes any run of empty lines from the end of a
// block of text so unified diffs don't leave a dangling blank row.
func trimTrailingBlankLines(s string) string {
	s = strings.TrimRight(s, "\n")
	// Strip trailing lines that are whitespace-only (single space + newline
	// is what difflib emits for an unchanged empty line).
	for {
		idx := strings.LastIndex(s, "\n")
		tail := s[idx+1:]
		if strings.TrimSpace(tail) != "" {
			break
		}
		if idx < 0 {
			return ""
		}
		s = s[:idx]
	}
	return s
}

func printIndented(s, prefix string) {
	for _, line := range strings.SplitAfter(s, "\n") {
		if line == "" {
			continue
		}
		fmt.Print(prefix + line)
		if !strings.HasSuffix(line, "\n") {
			fmt.Println()
		}
	}
}
