package cmd

import (
	"os"
	"os/exec"
	"runtime"
)

type wayOptions struct {
	signal, noBrowser, opener bool
	system                    string
	env                       func(string) string
}

var browserAvailable = func() bool {
	_, err := exec.LookPath(browserCommand(runtime.GOOS))
	return err == nil
}

func chooseWay(o wayOptions) (signInWay, bool) {
	switch {
	case o.noBrowser:
		return wayCode, false
	case !o.signal:
		return wayCode, true
	case o.env("SSH_CONNECTION") != "" || o.env("SSH_TTY") != "":
		return wayCode, false
	case o.system == "linux" && o.env("DISPLAY") == "" && o.env("WAYLAND_DISPLAY") == "":
		return wayCode, false
	case !o.opener:
		return wayCode, false
	default:
		return wayLocal, true
	}
}

func signInChoice(signal, autoOpen bool) (signInWay, bool) {
	return chooseWay(wayOptions{signal: signal, noBrowser: !autoOpen, system: runtime.GOOS, env: os.Getenv, opener: signal && autoOpen && browserAvailable()})
}
