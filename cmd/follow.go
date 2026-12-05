package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/runos-official/cli/internal/jobs"

	"github.com/spf13/cobra"
)

var followCmd = &cobra.Command{
	Use:   "follow <job-id>",
	Short: "Follow a job's progress until completion",
	Long: `Follow a job's progress in real-time until it completes or fails.

To get a list of job IDs, use:
  runos jobs list

Example:
  runos follow abc123-def456-...

With --json, the human-readable progress lines route to stderr and a
single JSON envelope describing the terminal job status emits on stdout
when the job finishes, so CI pipelines can pipe stdout into jq while
still observing progress via stderr.

For a job that deletes backup files, the follow reads the deletion and
prints every file with its outcome. It fails when a file remains. For a
service delete that asked for its backup files, the follow prints the
delete command of each backup owner and sends no delete.`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runFollow,
}

func init() {
	followCmd.Flags().BoolP("json", "j", false, "Emit terminal job status as a JSON envelope on stdout; route human progress lines to stderr")
	addRetiredScopedFlag(followCmd)
}

func runFollow(cmd *cobra.Command, args []string) error {
	jobID := args[0]
	if jobID == "" {
		// Args:ExactArgs(1) accepts an explicit "" positional, but an
		// empty job id is a user error (CI doing `runos follow "$JOB_ID"`
		// with JOB_ID unset). Surface a clear diagnostic instead of
		// silently hitting jobs.ValidateJobID's UUID-shape message.
		return fmt.Errorf("job id is required, got empty value. Use 'runos jobs list' to find the id you want")
	}
	if !jobs.ValidateJobID(jobID) {
		return fmt.Errorf("invalid job id %q: expected UUID shape (8-4-4-4-12 hex). Use 'runos jobs list' to find the id you want", jobID)
	}

	jsonOutput, _ := cmd.Flags().GetBool("json")

	svc, err := jobs.NewService()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	followWriter := io.Writer(os.Stdout)
	if jsonOutput {
		followWriter = os.Stderr
	}

	// The one follow rule (story 491): the progress endpoint first, and
	// the general follow only when its first read answers 404 or 403.
	terminal, followErr := jobs.FollowJobProgressFirst(ctx, svc, jobID, followWriter)
	followErr = reportFollowedBackups(terminal, jobID, followErr, followWriter)

	if !jsonOutput {
		return followErr
	}

	// --json: human progress already went to stderr above; the final
	// JobStatus shape (id/type/status/progress/currentStep/error) still
	// emits as a single JSON document on stdout (finding 1351: a
	// progress-served follow maps into the same shape through
	// jobs.ProgressToJobStatus). Mirrors the deploy --follow --json
	// contract so CI consumers can pipe stdout into jq. Issue 99.
	if terminal == nil {
		return followErr
	}
	out, mErr := json.MarshalIndent(terminal, "", "  ")
	if mErr != nil {
		if followErr != nil {
			return followErr
		}
		return mErr
	}
	fmt.Println(string(out))
	return followErr
}
