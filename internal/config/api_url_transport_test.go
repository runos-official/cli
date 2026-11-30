package config

import (
	"strings"
	"testing"
)

// FCR 1577. The CLI sends the account credential to the API URL on every call, so a plain http
// URL is refused unless the host is this machine.
func TestValidateTransportURL(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		ok          bool
	}{
		{"https", "https://api.example.com", true},
		{"https upper case scheme", "HTTPS://api.example.com", true},
		{"http on localhost", "http://localhost:3025", true},
		{"http on 127.0.0.1", "http://127.0.0.1:3025", true},
		{"http on ::1", "http://[::1]:3025", true},
		{"http elsewhere", "http://api.example.com", false},
		{"http on a documentation address", "http://192.0.2.1:3025", false},
		{"http on a name that starts with localhost", "http://localhost.example.com", false},
		{"another scheme", "ftp://api.example.com", false},
		{"no host", "http://", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTransportURL(tc.value)
			if (err == nil) != tc.ok {
				t.Fatalf("ValidateTransportURL(%q) = %v, want ok=%v", tc.value, err, tc.ok)
			}
			if err != nil && !strings.Contains(err.Error(), "https") {
				t.Errorf("the refusal must name the fix, got %q", err)
			}
		})
	}
}

// RUNOS_API_URL used to bypass every check. The selected URL is checked whatever its source, and
// the refusal names the source so the person knows what to change.
func TestCheckAPIURLTransport(t *testing.T) {
	for _, tc := range []struct {
		name, env, stored string
		nilConfig         bool
		wantSource        string
	}{
		{name: "https stored", stored: "https://api.example.com"},
		{name: "loopback env", env: "http://127.0.0.1:3025", stored: "https://api.example.com"},
		{name: "cleartext env", env: "http://api.example.com", stored: "https://api.example.com", wantSource: "RUNOS_API_URL"},
		{name: "cleartext env with no config", env: "http://api.example.com", nilConfig: true, wantSource: "RUNOS_API_URL"},
		{name: "cleartext stored", stored: "http://api.example.com", wantSource: "api-url"},
		{name: "env wins over a cleartext stored value", env: "https://api.example.com", stored: "http://api.example.com"},
		{name: "nothing selected", nilConfig: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RUNOS_API_URL", tc.env)
			var cfg *Config
			if !tc.nilConfig {
				cfg = &Config{ConductorURL: tc.stored}
			}
			err := CheckAPIURLTransport(cfg)
			if tc.wantSource == "" {
				if err != nil {
					t.Fatalf("unexpected refusal: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want a refusal naming %s, got nil", tc.wantSource)
			}
			if !strings.Contains(err.Error(), tc.wantSource) {
				t.Errorf("refusal %q must name the source %q", err, tc.wantSource)
			}
		})
	}
}
