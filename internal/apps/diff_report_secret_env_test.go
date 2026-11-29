package apps

import (
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// TestServerSecretEnvField is the rule of story 491 (ruling on question
// 485): the server's yaml names the secret file only when the server
// holds a secret key that no requires entry owns, the same way for a
// credential that reads values and for one that reads key names only.
func TestServerSecretEnvField(t *testing.T) {
	linked := &PulledApp{ID: "ab123", CID: "k1", Requires: map[string]ServiceRequirement{
		"db": {Type: "postgresql", Env: map[string]string{"uri": "DATABASE_URL"}},
	}}
	bare := &PulledApp{ID: "ab123", CID: "k1"}
	const named = ".runos.k1.ab123.env"
	cases := []struct {
		name   string
		state  *PulledApp
		read   deploy.SecretEnvRead
		values map[string]string
		want   string
	}{
		{"values: a user key", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvValues}, map[string]string{"API_TOKEN": "v", "DATABASE_URL": "v"}, named},
		{"values: only a requires-owned key", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvValues}, map[string]string{"DATABASE_URL": "v"}, ""},
		{"values: the same key with no requires entry is a user key", bare, deploy.SecretEnvRead{Mode: deploy.SecretEnvValues}, map[string]string{"DATABASE_URL": "v"}, named},
		{"values: none", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvValues}, nil, ""},
		{"names: a user key", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvNames, Keys: []string{"API_TOKEN"}}, nil, named},
		{"names: only platform-injected keys", bare, deploy.SecretEnvRead{Mode: deploy.SecretEnvNames, PlatformInjectedKeys: []string{"DATABASE_URL"}}, nil, ""},
		{"names: a key listed as user-set but owned by requires", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvNames, Keys: []string{"DATABASE_URL"}}, nil, ""},
		{"names unavailable", linked, deploy.SecretEnvRead{Mode: deploy.SecretEnvNamesUnavailable}, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := serverSecretEnvField(tc.state, tc.read, tc.values); got != tc.want {
				t.Errorf("serverSecretEnvField = %q, want %q", got, tc.want)
			}
		})
	}
}
