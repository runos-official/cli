package mcp

import (
	"fmt"
	"io"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// watchReport lets a test act while the report of a completed delete is written, between two
// steps of the client. A var so that a test can replace it; production code never does.
var watchReport = func(report io.Writer) io.Writer { return report }

// signIn reads the saved config of one request and resolves its token. A request of a
// confirmation is refused with a dynacmd.AccountMovedError when the saved sign-in left
// confirmed; the zero Destination binds nothing. A non-nil sent receives where the request
// goes. The check comes before the token, because to resolve it can refresh a sign-in and
// write the config.
func (e *CommandExecutor) signIn(cmdDef manifest.Command, confirmed dynacmd.Destination, sent *dynacmd.Destination) (*config.Config, string, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, "", fmt.Errorf("failed to load config: %w", err)
	}
	if err := confirmed.StillSaved(cfg); err != nil {
		return nil, "", err
	}
	token, err := e.getAuthToken(cfg)
	if err != nil {
		return nil, "", fmt.Errorf("authentication required: run 'runos login' first")
	}
	if sent != nil {
		*sent = dynacmd.SentTo(cmdDef, cfg, e.baseURL)
	}
	return cfg, token, nil
}
