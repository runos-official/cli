package config

import (
	"net/http"
	"strings"
	"testing"
)

const userInfoMarker = "s3cr3t-marker"

// FCR 3288: net/http prints the user name of an address when a request fails, and a user name can
// be a token. The address in force therefore carries no user information at all.
func TestTheAddressInForceHasNoUserInformation(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"https://" + userInfoMarker + "@api.example.test", "https://api.example.test"},
		{"https://" + userInfoMarker + ":pw@api.example.test:8443/v1/", "https://api.example.test:8443/v1/"},
		{"https://user:" + userInfoMarker + "@api.example.test/a%2Fb?x=1", "https://api.example.test/a%2Fb?x=1"},
		{"https://user:a@" + userInfoMarker + "@api.example.test", "https://api.example.test"},
		{"http://" + userInfoMarker + "@127.0.0.1:3000", "http://127.0.0.1:3000"},
		{"https://api.example.test/@scope", "https://api.example.test/@scope"},
		{"https://api.example.test", "https://api.example.test"},
		{"", ""},
	} {
		for _, variables := range []bool{true, false} {
			c := &Config{ConductorURL: tc.value, ConsoleURL: tc.value}
			t.Setenv("RUNOS_API_URL", "")
			t.Setenv("CONSOLE_URL", "")
			if variables {
				c = &Config{}
				t.Setenv("RUNOS_API_URL", tc.value)
				t.Setenv("CONSOLE_URL", tc.value)
			}
			for name, got := range map[string]string{"api": c.GetAPIURL(), "quiet": c.GetAPIURLQuiet(), "console": c.GetConsoleURL()} {
				if got != tc.want {
					t.Errorf("%s of %q = %q, want %q", name, tc.value, got, tc.want)
				}
			}
		}
	}
}

func TestAFailedRequestPrintsNoUserName(t *testing.T) {
	t.Setenv("RUNOS_API_URL", "http://"+userInfoMarker+":pw@127.0.0.1:1")
	_, err := http.Get((&Config{}).GetAPIURL() + "/clusters")
	if err == nil || strings.Contains(err.Error(), userInfoMarker) {
		t.Errorf("err = %v, want one without the user name", err)
	}
}

func TestAnEnvironmentMismatchPrintsNoUserInformation(t *testing.T) {
	stored := "https://old:" + userInfoMarker + "@api.one.example.test"
	t.Setenv("RUNOS_API_URL", "https://"+userInfoMarker+"@api.two.example.test")
	t.Setenv("CONSOLE_URL", "")
	m := CheckEnvironmentConsistency(&Config{AuthIssuer: "https://id.one.example.test", ConductorURL: stored}, ConsistencyFull)
	if m == nil {
		t.Fatal("setup: no mismatch")
	}
	text := strings.Join(append(append(m.Details, m.URLs...), m.Summary, m.Fix), "\n")
	if strings.Contains(text, userInfoMarker) || !strings.Contains(text, "https://api.two.example.test") {
		t.Errorf("the mismatch says:\n%s", text)
	}
}

func TestPrintedAddress(t *testing.T) {
	for value, want := range map[string]string{
		"https://user:pw@api.example.test/v1": "https://api.example.test/v1",
		"https://api.example.test/v1":         "https://api.example.test/v1",
		"user:pw@api.example.test":            hiddenAddress,
		"https://user:p/w@api.example.test":   hiddenAddress,
		"https://user:pw%zz@api.example.test": hiddenAddress,
		"https://tok/en@api.example.test":     hiddenAddress,
		"api.example.test":                    "api.example.test",
		"":                                    "",
	} {
		if got := PrintedAddress(value); got != want {
			t.Errorf("PrintedAddress(%q) = %q, want %q", value, got, want)
		}
	}
}
