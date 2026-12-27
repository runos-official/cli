package output

import (
	"fmt"

	"github.com/runos-official/cli/internal/manifest"
)

// formatWireguardStats says whether the VPN interface is up above the table of devices. An empty
// table alone looks the same for a VPN that nobody uses and for one that is down. A server that
// does not send the state keeps the plain table.
func (f *Formatter) formatWireguardStats(data []byte, definition *manifest.Output) (bool, error) {
	envelope, ok := decodeJSONObject(data)
	if !ok {
		return false, nil
	}
	_, hasPeers := envelope["peers"].([]any)
	interfaceUp, hasState := envelope["interfaceUp"]
	if !hasPeers || !hasState {
		return false, nil
	}
	state := "not known"
	switch interfaceUp {
	case true:
		state = "up"
	case false:
		state = "down"
	}
	fmt.Println("VPN interface: " + state)
	return true, f.formatArray(data, definition.FieldNames())
}
