//go:build linux

package securestore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// SecretService stores items in the freedesktop Secret Service (GNOME
// Keyring, KWallet) through secret-tool(1). The secret goes in on stdin.
// Built for Linux; not yet run against a Secret Service.
type SecretService struct{ Service string }

// NewSecretService returns a Secret Service store for one service name.
func NewSecretService(service string) *SecretService { return &SecretService{Service: service} }

// Kind names the backend.
func (s *SecretService) Kind() string { return "linux-secret-service" }

// Available needs secret-tool and a session bus. A headless container has
// neither, so Open then refuses with cli.no_secure_store.
func (s *SecretService) Available() bool {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return false
	}
	return os.Getenv("DBUS_SESSION_BUS_ADDRESS") != ""
}

func (s *SecretService) attrs(item string) ([]string, error) {
	if err := checkName("service", s.Service); err != nil {
		return nil, err
	}
	if err := checkName("item", item); err != nil {
		return nil, err
	}
	return []string{"service", s.Service, "account", item}, nil
}

func (s *SecretService) Set(item string, secret []byte) error {
	a, err := s.attrs(item)
	if err != nil {
		return err
	}
	cmd := exec.Command("secret-tool", append([]string{"store", "--label=" + s.Service}, a...)...)
	cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString(secret))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("securestore: secret-tool store: %v: %s", err, stderr.String())
	}
	got, err := s.Get(item)
	if err != nil || !bytes.Equal(got, secret) {
		return errors.New("securestore: secret service read-back failed")
	}
	return nil
}

func (s *SecretService) Get(item string) ([]byte, error) {
	a, err := s.attrs(item)
	if err != nil {
		return nil, err
	}
	out, err := lookupSecret(a)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
}

func lookupSecret(attrs []string) ([]byte, error) {
	out, err := exec.Command("secret-tool", append([]string{"lookup"}, attrs...)...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 && len(out) == 0 && len(ee.Stderr) == 0 {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("securestore: secret-tool lookup: %v", err)
	}
	return out, nil
}

func (s *SecretService) Delete(item string) error {
	a, err := s.attrs(item)
	if err != nil {
		return err
	}
	// Lookup can unlock an item before clear. Clear matches attributes
	// and can remove an item whose value cannot be decoded.
	if _, err := lookupSecret(a); err != nil {
		return err
	}
	if err := exec.Command("secret-tool", append([]string{"clear"}, a...)...).Run(); err != nil {
		return fmt.Errorf("securestore: secret-tool clear: %w", err)
	}
	return nil
}

func platformStore(service string) (Store, bool) {
	s := NewSecretService(service)
	return s, s.Available()
}
