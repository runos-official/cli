package deploy

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// fakeSecretSource answers ReadSecretEnv's two reads from fixed values
// and counts the deploy-state calls.
type fakeSecretSource struct {
	values     map[string]string
	valueErr   error
	state      *DeployState
	stateErr   error
	stateCalls int
}

func (f *fakeSecretSource) GetAppSecretEnvVars(string) (map[string]string, error) {
	return f.values, f.valueErr
}

func (f *fakeSecretSource) GetDeployState(string) (*DeployState, error) {
	f.stateCalls++
	return f.state, f.stateErr
}

func TestReadSecretEnv(t *testing.T) {
	names := &DeployState{
		SecretEnvKeys: &SecretEnvKeys{Keys: []string{"B", "A", "DB_URL"}, PlatformInjectedKeys: []string{"DB_URL"}},
		Capabilities:  DeployCapabilities{EnvPreserved: true},
	}
	transport := errors.New("request failed: connection reset")
	cases := []struct {
		name          string
		src           *fakeSecretSource
		wantMode      SecretEnvMode
		wantErr       bool
		wantErrStatus int
		wantStateCall int
		wantUserSet   []string
		wantPreserved bool
	}{
		{name: "value 200", src: &fakeSecretSource{values: map[string]string{"A": "v"}}, wantMode: SecretEnvValues},
		{name: "value 401, names 200", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 401}, state: names},
			wantMode: SecretEnvNames, wantStateCall: 1, wantUserSet: []string{"A", "B"}, wantPreserved: true},
		{name: "value 403, names 200", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, state: names},
			wantMode: SecretEnvNames, wantStateCall: 1, wantUserSet: []string{"A", "B"}, wantPreserved: true},
		{name: "value 403, capabilities absent", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, state: &DeployState{SecretEnvKeys: &SecretEnvKeys{Keys: []string{"A"}}}},
			wantMode: SecretEnvNames, wantStateCall: 1, wantUserSet: []string{"A"}},
		{name: "value 403, deploy-state 404", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, stateErr: &APIError{StatusCode: 404}},
			wantMode: SecretEnvNamesUnavailable, wantStateCall: 1},
		{name: "value 404 is an error", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 404}}, wantErr: true, wantErrStatus: 404},
		{name: "value 500 is an error", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 500}}, wantErr: true, wantErrStatus: 500},
		{name: "value transport error", src: &fakeSecretSource{valueErr: transport}, wantErr: true},
		{name: "deploy-state 500", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, stateErr: &APIError{StatusCode: 500}}, wantErr: true, wantErrStatus: 500, wantStateCall: 1},
		{name: "deploy-state transport error", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, stateErr: transport}, wantErr: true, wantStateCall: 1},
		{name: "deploy-state 403", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, stateErr: &APIError{StatusCode: 403}}, wantErr: true, wantErrStatus: 403, wantStateCall: 1},
		{name: "deploy-state without secretEnvKeys", src: &fakeSecretSource{valueErr: &APIError{StatusCode: 403}, state: &DeployState{}}, wantErr: true, wantStateCall: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadSecretEnv(tc.src, "ab123")
			if tc.src.stateCalls != tc.wantStateCall {
				t.Errorf("deploy-state calls = %d, want %d", tc.src.stateCalls, tc.wantStateCall)
			}
			if tc.wantErr {
				if err == nil {
					t.Fatalf("got mode %q, want an error", got.Mode)
				}
				if tc.wantErrStatus != 0 && statusOf(err) != tc.wantErrStatus {
					t.Errorf("error status = %d, want %d (%v)", statusOf(err), tc.wantErrStatus, err)
				}
				if got.Mode != "" {
					t.Errorf("an error returned mode %q; want none", got.Mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("ReadSecretEnv: %v", err)
			}
			if got.Mode != tc.wantMode {
				t.Errorf("mode = %q, want %q", got.Mode, tc.wantMode)
			}
			if !reflect.DeepEqual(got.UserSetKeys(), tc.wantUserSet) {
				t.Errorf("UserSetKeys = %v, want %v", got.UserSetKeys(), tc.wantUserSet)
			}
			if got.EnvPreserved != tc.wantPreserved {
				t.Errorf("EnvPreserved = %v, want %v", got.EnvPreserved, tc.wantPreserved)
			}
			if got.Mode != SecretEnvValues && got.Values != nil {
				t.Errorf("mode %q carries values", got.Mode)
			}
		})
	}
}

// TestGetDeployState_Wire pins the request path and the decode of the
// two contract D members this client reads, over real HTTP.
func TestGetDeployState_Wire(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Write([]byte(`{"app":{"id":"ab123"},"envVars":{},"secretEnvKeys":{"keys":["A","DB"],"platformInjectedKeys":["DB"]},"capabilities":{"decideOnly":true,"envPreserved":false}}`))
	}))
	t.Cleanup(srv.Close)
	state, err := NewService(srv.URL, "tok", "k1", "acc1").GetDeployState("ab123")
	if err != nil {
		t.Fatalf("GetDeployState: %v", err)
	}
	if gotPath != "/acc1/k1/apps/ab123/deploy-state" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("auth = %q", gotAuth)
	}
	if state.SecretEnvKeys == nil || strings.Join(state.SecretEnvKeys.Keys, ",") != "A,DB" || strings.Join(state.SecretEnvKeys.PlatformInjectedKeys, ",") != "DB" {
		t.Errorf("secretEnvKeys = %+v", state.SecretEnvKeys)
	}
	if !state.Capabilities.DecideOnly || state.Capabilities.EnvPreserved {
		t.Errorf("capabilities = %+v", state.Capabilities)
	}
}
