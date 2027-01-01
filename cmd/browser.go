package cmd

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
)

func browserCommand(system string) string {
	switch system {
	case "darwin":
		return "open"
	case "windows":
		return "rundll32"
	default:
		return "xdg-open"
	}
}

// openBrowser starts the confirmation page for runos access.
func openBrowser(url string) error {
	_, err := launchBrowser(url)
	return err
}

var launchBrowser = func(address string) (<-chan error, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return nil, fmt.Errorf("refusing to open non-HTTPS URL: %s", address)
	}
	args := []string{address}
	if runtime.GOOS == "windows" {
		args = []string{"url.dll,FileProtocolHandler", address}
	}
	cmd := exec.Command(browserCommand(runtime.GOOS), args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	return exit, nil
}
