package output

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

var wireguardStatsOutput = &manifest.Output{Type: "array", Fields: []manifest.OutputField{
	{Name: "publicKey"}, {Name: "endpoint"}, {Name: "allowedIPs"}, {Name: "lastHandshake"},
	{Name: "receivedBytes"}, {Name: "sentBytes"},
}}

const wireguardPeer = `{"publicKey":"peer-key","endpoint":"203.0.113.7:51820","allowedIPs":"192.0.2.7/32",` +
	`"lastHandshake":"2026-01-02T03:04:05.000Z","receivedBytes":12,"sentBytes":34}`

func wireguardStatsText(t *testing.T, body string) string {
	t.Helper()
	return captureStdout(t, func() {
		if err := NewFormatter(false).Format([]byte(body), wireguardStatsOutput); err != nil {
			t.Fatal(err)
		}
	})
}

func TestWireguardStatsNameTheStateOfTheInterface(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"up", `{"peers":[],"interfaceUp":true}`, "VPN interface: up\nNo items found\n"},
		{"down", `{"peers":[],"interfaceUp":false}`, "VPN interface: down\nNo items found\n"},
		{"not known", `{"peers":[],"interfaceUp":null}`, "VPN interface: not known\nNo items found\n"},
		{"a server that does not send the state", `{"peers":[]}`, "No items found\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wireguardStatsText(t, tc.body); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWireguardStatsKeepTheTableOfDevices(t *testing.T) {
	table := wireguardStatsText(t, `{"peers":[`+wireguardPeer+`]}`)
	if !strings.Contains(table, "203.0.113.7:51820") {
		t.Fatalf("no device in %q", table)
	}
	got := wireguardStatsText(t, `{"peers":[`+wireguardPeer+`],"interfaceUp":true}`)
	if want := "VPN interface: up\n" + table; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
