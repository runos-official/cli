package cmd

import (
	"fmt"

	"github.com/runos-official/cli/internal/deploy"
)

// unfinishedDeploy adds to err what stays on the server when a deploy stops between its
// preparation and its upload: the deploy job, which waits for the archive, and the record of a
// new app (FCR 1368). Nothing moves either of them on.
func unfinishedDeploy(err error, prep *deploy.PrepareResponse, newApp bool, cid string) error {
	text := fmt.Sprintf("The server still holds deploy job %s, which waits for the archive. Cancel it before you deploy again: runos jobs cancel %s", prep.JobID, prep.JobID)
	if newApp {
		appID := prep.AppID
		if appID == "" {
			appID = prep.OSID
		}
		text += fmt.Sprintf("\nThe server also holds the new app %s. The next deploy of this runos.yaml uses it. To remove it instead: runos apps delete %s --cid %s", appID, appID, cid)
	}
	return fmt.Errorf("%w\n%s", err, text)
}
