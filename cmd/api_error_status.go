package cmd

import (
	"errors"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
)

// apiErrorStatusCode extracts the HTTP status code from either of this
// repo's typed API-error shapes that a deploy read can return:
// deploy.APIError (the deploy package's own reads and the preparation
// routes) and apps.APIError (reads that call through internal/apps).
func apiErrorStatusCode(err error) (int, bool) {
	var deployErr *deploy.APIError
	if errors.As(err, &deployErr) {
		return deployErr.StatusCode, true
	}
	var appsErr *apps.APIError
	if errors.As(err, &appsErr) {
		return appsErr.StatusCode, true
	}
	return 0, false
}
