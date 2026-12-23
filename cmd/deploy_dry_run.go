package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/runos-official/cli/internal/deploy"
	"github.com/spf13/cobra"
)

// deployDryRunHelp is the --dry-run part of runos deploy's help.
const deployDryRunHelp = `
Dry run:
  runos deploy --dry-run [--json] asks the server what this deploy would
  change and whether this credential may make each change. It sends the
  same request as a real deploy, marked decideOnly. It uploads nothing,
  creates no archive, changes nothing on the server and writes no file
  of your project. Like every command, it can refresh the command list
  that the CLI keeps in its own directory. It prints every change the server detects with its kind, target
  and decision. Env vars, secret env vars, secret files and build args
  are listed apart, as set by the request, whenever the request carries
  them: the server does not compare their values. The request carries
  them from runos.yaml, from your env files and from --build-arg. An
  empty secretFiles list is listed there as a clear. It then prints each
  refused change with the permission it needs and, for a missing
  permission, where it is granted, and the overall decision. A refused
  domain name or an unsupported change is not lifted by any grant.
  --json prints the server's answer unchanged.

  A dry run needs an app id (id: in runos.yaml): a new app cannot be
  dry-run. VCS deploy has no dry run. A dry run runs the same local
  checks as a deploy (drift, code drift, secret env); --force skips the
  drift checks as it does for a deploy. It shows no prompt.

  Exit codes: 0 when the server permits every change; 2 when the server
  refuses at least one change; 1 for any other failure, including a
  server that does not support a dry run yet.`

// errNoVCSDryRun is the local refusal of a dry run of a VCS deploy.
var errNoVCSDryRun = errors.New("VCS deploy has no dry run: the server reads runos.yaml at the commit inside the job, so no decision exists before it starts")

// refuseDryRunFlags refuses, before any request, the flags a dry run
// cannot take: the VCS-only flags and --follow.
func refuseDryRunFlags(app, sha string, allowDirty, follow bool) error {
	if app != "" || sha != "" || allowDirty {
		return errNoVCSDryRun
	}
	if follow {
		return errors.New("--dry-run and --follow cannot be combined: a dry run starts no job to follow")
	}
	return nil
}

// refuseDryRunConfig refuses, before any request, a runos.yaml that has
// no dry run: a VCS app, or a new app with no id.
func refuseDryRunConfig(c *deploy.DeployConfig) error {
	if c.DeployType == "vcs" {
		return errNoVCSDryRun
	}
	if c.ID == "" {
		return errors.New("a new app has no dry run: the dry run compares runos.yaml with an existing app, and runos.yaml names no app id (id:)")
	}
	return nil
}

// requireDecideOnly allows the dry run only when deploy-state reports
// capabilities.decideOnly (ruling on question 453). A server without it
// would ignore decideOnly and perform a real preparation, so the check
// runs before the preparation route is called. A missing member, or a
// 404 on deploy-state, reads as false. Any other failed read is an
// error.
func requireDecideOnly(p *deployStatePhase, appID string) error {
	st, err := p.load(appID)
	if err != nil {
		return fmt.Errorf("failed to read the app's deploy state for the dry run: %w", err)
	}
	if st == nil {
		return fmt.Errorf("there is no app %s in this cluster, or this server does not support a dry run yet: the deploy-state read answered 404. Check id: and the cluster; nothing was sent to the preparation route", appID)
	}
	if !st.Capabilities.DecideOnly {
		return errors.New("this server does not support a dry run yet (its deploy state does not report the decideOnly capability); nothing was sent to the preparation route")
	}
	return nil
}

// dryRunRefusedError is a dry run whose decision is refuse. The answer
// is already printed, so the error prints nothing more; the process
// exits 2.
type dryRunRefusedError struct{}

func (*dryRunRefusedError) Error() string { return "the server refuses this deploy" }

// ExitCode is 2, so a script can tell a refusal from a failure (1).
func (*dryRunRefusedError) ExitCode() int { return 2 }

// runDeployDryRun sends the built body as a decide-only request and
// prints the server's answer: as received under --json, as text
// otherwise. It returns nil on permit and *dryRunRefusedError on
// refuse.
func runDeployDryRun(cmd *cobra.Command, svc *deploy.Service, deployConfig *deploy.DeployConfig, jsonOutput bool) error {
	decision, err := svc.DecideExistingAppDeployment(deployConfig.ID, deployConfig)
	if err != nil {
		return fmt.Errorf("dry run failed: %w", err)
	}
	if jsonOutput {
		var out bytes.Buffer
		if err := json.Indent(&out, decision.Raw, "", "  "); err != nil {
			return fmt.Errorf("failed to print the dry-run answer: %w", err)
		}
		fmt.Println(out.String())
	} else {
		deploy.WriteDecision(os.Stdout, decision)
	}
	if decision.Decision == "permit" {
		return nil
	}
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	return &dryRunRefusedError{}
}
