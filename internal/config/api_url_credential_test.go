package config

import (
	"io"
	"os"
	"strings"
	"testing"
)

// FCR 3288: an API URL can hold a credential, and no text of the CLI may print it.
func TestAPIURLTextsHideACredential(t *testing.T) {
	const secret = "s3cr3t-marker"
	for _, value := range []string{
		"http://" + secret + ":pw@api.example.test",
		"http://user:" + secret + "@api.example.test",
		"http://user:a/" + secret + "@api.example.test",
		"http://api.example.test/?token=" + secret,
		"http://api.example.test/#" + secret,
		"user:" + secret + "@api.example.test",
		"http://user:" + secret + "%zz@api.example.test",
	} {
		t.Setenv("RUNOS_API_URL", value)
		err := CheckAPIURLTransport(nil)
		if err == nil {
			t.Fatalf("%q was accepted", value)
		}
		warning := stderrOf(t, func() { (&Config{}).GetAPIURL() })
		if strings.Contains(err.Error()+warning, secret) {
			t.Errorf("the credential is printed for %q:\n%s\n%s", value, err, warning)
		}
	}
}

func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}
