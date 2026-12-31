package vpn

// service is the OS-specific installer for the daemon: the launchd LaunchDaemon on macOS, a
// systemd unit on Linux, a Windows service on Windows. `runos vpn install` needs admin once
// (decision 5) because creating the service and, later, a network interface does on every OS.
//
// The installer is deliberately tiny and declarative: it writes one service definition that runs
// `runos vpn daemon`, loads it, and reports exactly what it wrote so `uninstall` can undo it.
type service interface {
	// Install writes and loads the service so `runos vpn daemon` runs as root. execPath is the
	// absolute path of the running runos binary; socketGroup is the group that may reach the
	// control socket (the installing user's primary group), so their CLI needs no sudo.
	// Install writes the OS service definition. `groupExplicit` records that a person NAMED the
	// group rather than the installer deriving it, which the daemon needs: it self-heals a derived
	// group that cannot reach anybody, and must never overrule a choice somebody made.
	Install(execPath, socketGroup string, groupExplicit bool) error
	// Uninstall stops and removes the service and the socket. Idempotent.
	Uninstall() error
	// Installed reports whether the service exists on this machine, so that Restart can start it,
	// running or not. It needs no admin.
	Installed() bool
	// Running reports whether the service is loaded.
	Running() (bool, error)
	// Restart stops and starts the service so it picks up the binary currently on disk. The
	// service definition runs the same file the CLI self-updates, so after an update the
	// PROCESS lags the binary until this runs; version skew ("unknown op") is the symptom.
	Restart() error
	// Describe returns one plain sentence saying how the service runs on this OS, for the install
	// command to print under its headline. No paths: a person installing a VPN wants to know it
	// runs in the background and starts at boot, not where the unit file lives.
	Describe() string
}

// launchdInstalled decides Installed on a Mac. A plist that launchd has not loaded, as a failed install
// leaves it, does not count: a restart cannot start it, and a new install loads it. When launchd does
// not say, the plist decides.
func launchdInstalled(plist bool, loaded func() (bool, error)) bool {
	if !plist {
		return false
	}
	is, err := loaded()
	return is || err != nil
}
