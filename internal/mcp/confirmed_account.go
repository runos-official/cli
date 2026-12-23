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

// refuseOtherAPI refuses a request when the saved sign-in belongs to another API address than the
// one this server started with. The server keeps its address and its command list, and the account
// and the credential come from the saved sign-in, so the request would carry the credential of one
// environment to the API of another (FCR 3285).
func (e *CommandExecutor) refuseOtherAPI(cfg *config.Config) error {
	now := cfg.GetAPIURLQuiet()
	if now == config.WithoutUserInfo(e.baseURL) {
		return nil
	}
	return fmt.Errorf("the saved sign-in changed to the API address %s, and this MCP server was started for %s. Nothing was sent. Restart this MCP server to use the new sign-in, or switch back with `runos config env`",
		config.ShownAddress(now), config.ShownAddress(e.baseURL))
}

// refuseChangedAPI is refuseOtherAPI on the saved sign-in of this moment. A config that cannot be
// read refuses nothing here: the call reads it again and reports it.
func (e *CommandExecutor) refuseChangedAPI() error {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return e.refuseOtherAPI(cfg)
}

// refuseChangedAPI covers what does not pass the executor: a tool that starts a runos program,
// which reads the new sign-in and would act in the new environment, and a refresh of the command
// list, which would send the new credential to the old API.
func (s *Server) refuseChangedAPI() error {
	if e, ok := s.executor.(interface{ refuseChangedAPI() error }); ok {
		return e.refuseChangedAPI()
	}
	return nil
}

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
	if err := e.refuseOtherAPI(cfg); err != nil {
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
