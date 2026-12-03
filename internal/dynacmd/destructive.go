package dynacmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// destructiveVerbSegments is the curated set of WHOLE command-path final
// segments that imply destructive semantics regardless of HTTP method.
// Pre-fix (#23) the guard fired only on Method=DELETE, but conductor
// uses POST/PATCH for many irreversible ops. These three read as
// destructive only as a phrase, so they are matched whole:
//   - clear-cache, set-data (Valkey/Redis-style state overwrites)
//   - exec-sql (postgres/mysql/clickhouse arbitrary SQL exec, destructive
//     when --read-write is set, and the guard errs on the safe side by
//     gating both modes)
//
// The mcp signal isn't a reliable discriminator: clear-cache and set-
// data report "write" alongside non-destructive ops like add/update,
// while exec-sql reports "sensitive_write". The verb catalogue is what
// conductor's actual irreversibility classification looks like in the
// manifest namespaces.
var destructiveVerbSegments = map[string]bool{
	"clear-cache": true,
	"set-data":    true,
	"exec-sql":    true,
}

// vmPowerVerbs are the `vms/` verbs that interrupt a running guest. `start` and `resume` are
// deliberately absent: bringing a machine up harms nothing.
var vmPowerVerbs = map[string]bool{
	"stop":    true,
	"restart": true,
	"pause":   true,
}

// destructiveVerbTokens are the verbs that make a command destructive
// wherever they sit in the final path segment, matched as whole
// hyphen-delimited words.
//
// Review 2 item 6: the old matcher tried the whole segment and its
// LEADING token only, so `clusters/etcd-remove-member` (a quorum member
// dropped) and `services/prometheus/{id}/custom-rules-delete` escaped
// both --yes and the MCP confirm, because their verb sits in the middle
// or at the end. Measured against the live 41.0.0 manifest, tokenising
// reclassifies exactly those two commands and nothing else.
//
// Whole words, never substrings: `list-deleted` reads records and must
// stay ungated.
var destructiveVerbTokens = map[string]bool{
	"delete": true,
	"drain":  true,
	"reset":  true,
	"revoke": true,
	"remove": true,
	"drop":   true,
	// Goal 23 F26. `storage-groups/wipe-device` destroys every byte on a disk irreversibly and
	// was the ONLY destructive storage verb that executed on first ask, while remove-device and
	// remove-node (which merely edit records) both demanded --yes. Measured on a live cluster:
	// it took a disk holding a running VM's DRBD replica and reported success.
	"wipe":  true,
	"flush": true,
	"purge": true,
	// Goal 23 review. `storage-groups/evict-node` runs `linstor node lost`, which drops every
	// replica the node held. It must demand --yes exactly like wipe-device.
	"evict": true,
	// FCR 805. unconfigure-backups removes every backup job and ran on first ask while
	// delete-backup asked; uninstall-alertmanager removes Alertmanager and its routing.
	"unconfigure": true,
	"uninstall":   true,
}

// IsDestructiveCommand reports whether cmdDef needs a confirmation
// guard before reaching the wire. Two signals contribute:
//
//  1. Method=DELETE: every DELETE-method endpoint in the manifest is
//     destructive by definition.
//  2. Command path verb: many destructive ops are POST or PATCH under
//     conductor's REST shape (clear-cache, drain, reset, exec-sql,
//     delete-bucket, revoke-database, etcd-remove-member, ...). The final
//     path segment is matched whole against destructiveVerbSegments, then
//     word by word against destructiveVerbTokens, so the verb is caught
//     wherever it sits in a compound segment.
//
// Tagging on method + verb instead of an ad-hoc allow-list means new
// destructive endpoints inherit the prompt automatically when the
// conductor manifest grows.
//
// Exported because internal/mcp asks the same question: an MCP caller
// has to state confirm=true on the same set of verbs the CLI demands
// --yes for, and one classifier is the only way the two surfaces cannot
// disagree about what is dangerous (goal 19 A14).
func IsDestructiveCommand(cmdDef manifest.Command) bool {
	if strings.EqualFold(cmdDef.Method, "DELETE") {
		return true
	}
	// A GET changes nothing, whatever its path reads like (goal 23, F11 bonus).
	// `nodes/delete-preflight` is documented "Advisory only, never blocks the delete" and was
	// confirmed read-only on live hardware, and the `delete-` prefix match gated it behind a
	// destructive prompt. A read behind that prompt trains operators to type --yes without
	// reading it, which is the opposite of what the prompt exists for.
	if strings.EqualFold(cmdDef.Method, "GET") {
		return false
	}
	last := lastPathSegment(cmdDef.Command)
	if last == "" {
		return false
	}
	// Maintenance-scripts run triggers are destructive by category: every
	// registered script's `run` invocation reboots / cordons / drains /
	// otherwise mutates cluster state, and this gate inherits the prompt
	// for any future script the registry surfaces without enumerating
	// individual script ids. Tagged on path containment + final segment
	// so unrelated commands that happen to end in `run` (none today, but
	// hypothetical future ones) aren't falsely gated. Regression target:
	// foreman #37 / Story 50. A script the server marks readOnlyUnless
	// (FCR 1909) keeps --yes registered here; destructivePromptApplies and
	// IsDestructiveInvocation drop the prompt per call.
	if last == "run" && strings.Contains(cmdDef.Command, "maintenance-scripts/") {
		return true
	}
	// Goal 23 F8 item 3. `vms stop`, `vms restart` and `vms pause` take a customer's machine down
	// and required no confirmation, while `nodes delete` and `clusters reset` did. The console
	// gained confirmations for stop and restart; the CLI did not, so the two surfaces disagreed
	// about which verbs are dangerous. Scoped to `vms/` on purpose: a service restart is a
	// process coming back in seconds and CI workflows expect to run it unattended, while a guest
	// operating system being cut off is not the same event.
	if strings.HasPrefix(cmdDef.Command, "vms/") && vmPowerVerbs[last] {
		return true
	}
	if destructiveVerbSegments[last] {
		return true
	}
	for _, token := range strings.Split(last, "-") {
		if destructiveVerbTokens[token] {
			return true
		}
	}
	return false
}

// destructivePromptApplies decides whether confirmDestructive should
// actually fire for a given cobra invocation. It starts from
// IsDestructiveCommand (which still drives --yes flag registration in
// buildLeafCommand) and adds per-command runtime carve-outs:
//
//   - exec-sql (postgresql / mysql / clickhouse) is only destructive in
//     read-write mode. The default invocation runs a read-only SELECT
//     and shouldn't force --yes; training operators to bypass the
//     prompt for every diagnostic query was a real footgun (foreman
//     #140). When --read-write is true, the prompt fires as before.
//
//   - a command carrying the server's readOnlyUnless marker prompts only
//     when the named field holds a listed value (FCR 1909,
//     readonly_unless.go). A marker the CLI cannot honour keeps the prompt.
//
// Other destructive verbs (delete / drain / reset / clear-cache / ...)
// have no read-only mode and stay gated unconditionally.
func destructivePromptApplies(c *cobra.Command, cmdDef manifest.Command) bool {
	if !IsDestructiveCommand(cmdDef) {
		return false
	}
	// FCR 1909: the server marks some commands read-only unless one field
	// holds a listed value (readonly_unless.go). Unmarked commands skip this.
	if cmdDef.ReadOnlyUnless != nil && !cliInvocationDestructive(c, cmdDef) {
		return false
	}
	if lastPathSegment(cmdDef.Command) == "exec-sql" {
		if c != nil && c.Flags().Lookup("read-write") != nil {
			rw, _ := c.Flags().GetBool("read-write")
			if !rw {
				return false
			}
		}
	}
	return true
}

// lastPathSegment returns the final `/`-delimited segment of a manifest
// command path, e.g. "services/postgresql/{id}/exec-sql" -> "exec-sql".
// Used by IsDestructiveCommand's verb-pattern matcher.
func lastPathSegment(cmd string) string {
	if i := strings.LastIndex(cmd, "/"); i >= 0 {
		return cmd[i+1:]
	}
	return cmd
}

// destructiveVerb renders a manifest command path as a space-delimited
// CLI invocation for the confirmation prompt, stripping `{name}`
// placeholders so the user sees `services valkey clear-cache` rather
// than `services valkey {id} clear-cache`.
func destructiveVerb(cmdPath string) string {
	parts := strings.Split(cmdPath, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if placeholderRegex.MatchString(p) {
			continue
		}
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, " ")
}

// confirmDestructive prompts on stderr for a y/N response before a
// destructive endpoint is dispatched, or refuses outright when no
// human is available to answer. Returns nil to proceed.
//
// Contract:
//   - --yes / -y set: skip prompt, proceed. Mirrors `runos deploy`.
//   - stdin is a TTY: print prompt; user must type y/yes to proceed. The
//     executor then sends the call only to the account and the cluster of
//     the question (confirmed_target.go).
//   - stdin is NOT a TTY and --yes not set: REFUSE with a typed error
//     that names the --yes flag. This is the LLM/MCP/CI/--json case
//     the original bug (#23) called out: a no-prompt auto-proceed
//     against a typoed id is exactly the unrecoverable footgun the
//     guard exists to prevent.
//
// The non-TTY refusal differs from `runos deploy`'s confirmDeploy,
// which auto-proceeds in CI for the additive (deploy) operation.
// DELETE is destructive and never inherits CI's implicit permission.
func confirmDestructive(c *cobra.Command, cmdDef manifest.Command, args []string) error {
	rememberConfirmed(c, nil)
	if skip, _ := c.Flags().GetBool("yes"); skip {
		return nil
	}
	verb := destructiveVerb(cmdDef.Command)
	call, err := describeDestructiveCall(c, cmdDef, args)
	if err != nil {
		return err
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return confirmationRefusal(verb, call)
	}
	shown, err := questionDestination(cmdDef, call)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, confirmationPrompt(verb, call))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read confirmation: %w", err)
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer != "y" && answer != "yes" {
		return fmt.Errorf("%s cancelled", verb)
	}
	rememberConfirmed(c, &shown)
	return nil
}

// confirmationPrompt is the question a person at a terminal reads.
func confirmationPrompt(verb string, call destructiveCall) string {
	text := fmt.Sprintf("About to run `%s` against %s\n", verb, call.target) +
		"This is irreversible (the conductor may not be able to restore deleted state).\n"
	if call.backups != "" {
		text += call.backups + "\n"
	}
	return text + "Proceed? [y/N] "
}

// confirmationRefusal is the error of a run that no person can answer.
func confirmationRefusal(verb string, call destructiveCall) error {
	text := fmt.Sprintf(
		"%s is destructive and requires confirmation. Re-run with --yes to proceed (target: %s)",
		verb, call.target,
	)
	if call.backups != "" {
		text += ". " + call.backups
	}
	return errors.New(text)
}

// noTargetGiven renders the "no target" tail of a destructive prompt.
// When the command has an either-or rule (B12) it names the flags,
// because `storage-groups evict-node (no target given)` told the
// operator nothing about what was missing and the call went out anyway.
func noTargetGiven(cmdDef manifest.Command) string {
	names := exactlyOneOfFields(cmdDef.Command)
	if len(names) == 0 {
		return " (no target given)"
	}
	flags := make([]string, 0, len(names))
	for _, name := range names {
		flags = append(flags, "--"+flagNameFor(name))
	}
	return " (no target given: pass exactly one of " + strings.Join(flags, " or ") + ")"
}
