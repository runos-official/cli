package deploy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// contractDFixture is a contract D answer with every member set, plus a
// member the contract does not have that carries a secret value.
const contractDFixture = `{
  "app": {"id":"ab123","osid":"app-ab123","name":"demo","deployType":"cli","resourceRequirementClassId":"app.sl1.beff","cpuRequestMc":250},
  "envVars": {"LOG_LEVEL":"info"},
  "secretEnvKeys": {"keys":["API_TOKEN"],"platformInjectedKeys":["DATABASE_URL"]},
  "secretFiles": [{"filename":"cert.pem","mountPath":"/etc/certs","md5":"abc"}],
  "overrides": [{"id":"ov1","name":"patch","enabled":true,"data":"eA=="}],
  "requires": {"db":{"id":"pg1","type":"postgresql"}},
  "dependencies": [{"type":"postgresql","id":"pg1","name":"db"}],
  "cliArchives": {"cid":"k1","appId":"ab123","archives":[]},
  "networkAccess": [{"type":"RUNOS_PUBLIC_3000","name":"public","link":"https://demo.example.com"}],
  "domains": [
    {"fqdn":"a.example.com","port":3000,"proxied":false,"dnsStatus":"active"},
    {"fqdn":"b.example.com","port":8080,"proxied":true,"dnsStatus":null},
    {"fqdn":"a.example.com","port":8080,"proxied":false,"dnsStatus":"active"},
    {"fqdn":"","port":3000,"proxied":false,"dnsStatus":null}
  ],
  "capabilities": {"decideOnly":true,"envPreserved":false},
  "secretEnvVars": {"API_TOKEN":"sentinel-secret-value"}
}`

func decodeFixture(t *testing.T, body string) *DeployState {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/acc1/k1/apps/ab123/deploy-state" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	st, err := NewService(srv.URL, "tok", "k1", "acc1").GetDeployState("ab123")
	if err != nil {
		t.Fatalf("GetDeployState: %v", err)
	}
	return st
}

func TestDeployState_DecodesContractD(t *testing.T) {
	st := decodeFixture(t, contractDFixture)

	app, err := st.AppShow()
	if err != nil || app.DeployType != "cli" || app.ResourceRequirementClassID != "app.sl1.beff" || app.CPURequestMc != 250 {
		t.Errorf("AppShow = %+v, %v", app, err)
	}
	env, err := st.PlainEnvVars()
	if err != nil || !reflect.DeepEqual(env, map[string]string{"LOG_LEVEL": "info"}) {
		t.Errorf("PlainEnvVars = %v, %v", env, err)
	}
	deps, err := st.AppDependencies()
	if err != nil || !reflect.DeepEqual(deps, []AppDependency{{Type: "postgresql", ID: "pg1", Name: "db"}}) {
		t.Errorf("AppDependencies = %v, %v", deps, err)
	}
	links, err := st.NetworkAccessLinks()
	if err != nil || len(links) != 1 || links[0].Link != "https://demo.example.com" {
		t.Errorf("NetworkAccessLinks = %v, %v", links, err)
	}
	// One name per fqdn, in answer order, no empty name.
	domains, err := st.CustomDomains()
	if err != nil || len(domains) != 2 || domains[0].Fqdn != "a.example.com" || domains[0].Port != 3000 || domains[1].Fqdn != "b.example.com" {
		t.Errorf("CustomDomains = %+v, %v", domains, err)
	}
	if st.SecretEnvKeys == nil || !reflect.DeepEqual(st.SecretEnvKeys.Keys, []string{"API_TOKEN"}) {
		t.Errorf("SecretEnvKeys = %+v", st.SecretEnvKeys)
	}
	for _, name := range []string{"app", "envVars", "secretFiles", "overrides", "requires", "dependencies", "cliArchives", "networkAccess", "domains"} {
		if _, err := st.Member(name); err != nil {
			t.Errorf("Member(%s): %v", name, err)
		}
	}
}

// TestDeployState_KeepsNoSecretValue: a member outside contract D that
// carries a secret value is dropped by the decode, so nothing the CLI
// holds can print or write it.
func TestDeployState_KeepsNoSecretValue(t *testing.T) {
	st := decodeFixture(t, contractDFixture)
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "sentinel-secret-value") {
		t.Errorf("the decoded deploy state holds a secret value: %s", b)
	}
	if _, err := st.Member("secretEnvVars"); err == nil {
		t.Errorf("Member(secretEnvVars) answered; contract D has no such member")
	}
}

func TestDeployState_Capabilities(t *testing.T) {
	cases := []struct {
		name         string
		body         string
		decideOnly   bool
		envPreserved bool
	}{
		{"both true", `{"capabilities":{"decideOnly":true,"envPreserved":true}}`, true, true},
		{"both false", `{"capabilities":{"decideOnly":false,"envPreserved":false}}`, false, false},
		{"one member absent", `{"capabilities":{"envPreserved":true}}`, false, true},
		{"capabilities absent", `{}`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := decodeFixture(t, tc.body)
			if st.Capabilities.DecideOnly != tc.decideOnly || st.Capabilities.EnvPreserved != tc.envPreserved {
				t.Errorf("capabilities = %+v", st.Capabilities)
			}
		})
	}
	t.Run("404 answer", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		defer srv.Close()
		st, err := NewService(srv.URL, "tok", "k1", "acc1").GetDeployState("ab123")
		// A 404 is an APIError the caller reads as "no capabilities";
		// ReadSecretEnv's names_unavailable row covers that reading.
		if st != nil || statusOf(err) != http.StatusNotFound {
			t.Fatalf("GetDeployState = %v, %v; want a 404 APIError", st, err)
		}
	})
}

// TestDeployState_AbsentMemberIsAnError: an answer without a member a
// gate needs never reads as empty data.
func TestDeployState_AbsentMemberIsAnError(t *testing.T) {
	st := decodeFixture(t, `{"app":null,"capabilities":{}}`)
	checks := map[string]func() error{
		"app":           func() error { _, err := st.AppShow(); return err },
		"envVars":       func() error { _, err := st.PlainEnvVars(); return err },
		"dependencies":  func() error { _, err := st.AppDependencies(); return err },
		"networkAccess": func() error { _, err := st.NetworkAccessLinks(); return err },
		"domains":       func() error { _, err := st.CustomDomains(); return err },
	}
	for member, check := range checks {
		err := check()
		if err == nil || !strings.Contains(err.Error(), member) {
			t.Errorf("%s: err = %v, want an error naming the member", member, err)
		}
	}
}
