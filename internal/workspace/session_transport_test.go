package workspace

import (
	"fmt"
	"testing"
)

// FCR 1144: the pass is a credential, and a ws address would carry it in clear.
func TestParseSessionRefusesAnAddressInClear(t *testing.T) {
	for address, accepted := range map[string]bool{
		"wss://sessions.example.test/v1/session":  true,
		"ws://127.0.0.1:3025/v1/session":          true,
		"ws://localhost:3025/v1/session":          true,
		"ws://sessions.example.test/v1/session":   false,
		"http://sessions.example.test/v1/session": false,
		"ws://localhost.example.test/v1/session":  false,
		"sessions.example.test/v1/session":        false,
	} {
		body := fmt.Sprintf(`{"pass":"p1","url":%q,"subprotocols":["runos.session.v1"]}`, address)
		if _, err := ParseSession([]byte(body)); (err == nil) != accepted {
			t.Errorf("%s: err = %v, want accepted %v", address, err, accepted)
		}
	}
}
