package cmd

import (
	"io"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/jobs"
	"github.com/runos-official/cli/internal/manifest"
)

// reportFollowedBackups completes `runos follow` and `runos jobs follow` for a job that
// concerns backup files. For a delete job it prints the deletion and judges it. For a service
// delete that asked for its backup files it prints the second step and sends nothing, because
// a follow carries no confirmation. Every other job returns followErr as it is.
func reportFollowedBackups(job *jobs.JobStatus, jobID string, followErr error, w io.Writer) error {
	if job == nil || !job.IsTerminal() {
		return followErr
	}
	reporter := cachedBackupReporter(w)
	if handled, reportErr := reporter.Deletion(job); handled {
		if reportErr != nil {
			return reportErr
		}
		return followErr
	}
	if job.Status == "completed" {
		if list, listed := dynacmd.ParseBackupOwners(job.RawResult); listed {
			reporter.PrintOwners(list, jobID)
		}
	}
	return followErr
}

// cachedBackupReporter names and sends commands from the cached command list, without a
// manifest fetch. With no readable list the reporter says so where it needs a command. It
// never fails, so a job without the backup fields cannot be changed by it.
func cachedBackupReporter(w io.Writer) dynacmd.BackupReporter {
	apiURL := ""
	var cached *manifest.Manifest
	if cfg, err := config.Load(); err == nil {
		apiURL = cfg.GetAPIURL()
		if dir, err := config.Dir(); err == nil {
			if m, err := manifest.NewLoader(apiURL, dir).LoadLocal(); err == nil {
				cached = m
			}
		}
	}
	return dynacmd.NewExecutor(apiURL).BackupReporter(cached, w)
}
