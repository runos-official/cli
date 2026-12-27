package output

import "github.com/runos-official/cli/internal/manifest"

// formatKnownShape offers a response to each shape hook in order. Each hook detects ONE
// response shape and reports false for every other response, so a command that no hook
// recognises keeps the generic rendering.
func (f *Formatter) formatKnownShape(data []byte, definition *manifest.Output) (bool, error) {
	hooks := []func([]byte, *manifest.Output) (bool, error){
		f.formatTeardownEnvelope,
		f.formatMaintenanceView,
		f.formatAgentsList,
		f.formatBackupList,
		f.formatBackupDeletion,
		f.formatWireguardStats,
	}
	for _, hook := range hooks {
		if handled, err := hook(data, definition); handled {
			return true, err
		}
	}
	return false, nil
}
