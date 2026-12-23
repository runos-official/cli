package vmconsole

import (
	"testing"

	"github.com/runos-official/cli/internal/api"
)

// FCR 1144: the pass is a credential, and a ws address would carry it in clear.
func TestMintTicketRefusesAnAddressInClear(t *testing.T) {
	for address, accepted := range map[string]bool{
		"wss://sessions.example.test/v1/session":  true,
		"ws://127.0.0.1:3025/v1/session":          true,
		"ws://localhost:3025/v1/session":          true,
		"ws://sessions.example.test/v1/session":   false,
		"http://sessions.example.test/v1/session": false,
		"ws://localhost.example.test/v1/session":  false,
		"sessions.example.test/v1/session":        false,
	} {
		srv := serverReturning(t, 201, map[string]any{"pass": "p1", "url": address, "subprotocols": []string{"runos.session.v1"}}, nil)
		_, err := MintTicket(api.NewClient(srv.URL), "t", "a", "c", "v", KindSSH)
		srv.Close()
		if (err == nil) != accepted {
			t.Errorf("%s: err = %v, want accepted %v", address, err, accepted)
		}
	}
}
