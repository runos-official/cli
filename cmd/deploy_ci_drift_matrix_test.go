package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ciDriftRow is one row of story 491 criterion 10 (FCR 2897, FCR 2907;
// ruling on question 485): a deploy in CI, without a terminal, without
// --force and without --yes, with id, cid and aid in runos.yaml, against
// a deploy-state answer in the shape of Conductor c258d3ce
// (secretEnvKeys.keys holds user-set keys only). Every row runs for a
// deploy key (the secret value read answers 403: names-only mode) and
// for a person (the value read answers 200: values mode).
type ciDriftRow struct {
	name         string
	keys         []string // user-set secret keys on the server
	injected     []string // platform-injected secret keys on the server
	envPreserved bool
	secretEnv    string            // the yaml's secretEnv entry; "" for none
	secretFile   map[string]string // the file at secretEnv (or the canonical path); nil: no file

	wantDrift bool // the drift gate stops the deploy, in both modes
	// Preparation requests for a deploy key and for a person.
	keyPrepares, personPrepares int
	keyStop                     string   // a fragment of the key's refusal after the drift gate
	keyReports                  []string // server-only keys the key's run names without stopping
}

const ciDriftCanonical = ".runos.k1." + guardAppID + ".env"

var (
	userKeys     = []string{"API_TOKEN"}
	twoUserKeys  = []string{"API_TOKEN", "OTHER_TOKEN"}
	injectedKeys = []string{"DATABASE_URL"}
)

// ciDriftRows holds the ruled outcome of every row (question 485).
var ciDriftRows = []ciDriftRow{
	{name: "a: user keys, no secretEnv entry", keys: userKeys, injected: injectedKeys,
		wantDrift: true},
	{name: "a: user keys, no secretEnv entry, envPreserved", keys: userKeys, injected: injectedKeys, envPreserved: true,
		wantDrift: true},
	{name: "b1: user keys, custom secretEnv file missing", keys: userKeys, injected: injectedKeys,
		secretEnv: "secrets.env", keyStop: "secretEnv:", personPrepares: 1},
	{name: "b1: user keys, custom secretEnv file missing, envPreserved", keys: userKeys, injected: injectedKeys, envPreserved: true,
		secretEnv: "secrets.env", keyStop: "secretEnv:", personPrepares: 1},
	{name: "b2: user keys, canonical secretEnv file missing", keys: userKeys, injected: injectedKeys,
		secretEnv: ciDriftCanonical, keyStop: "API_TOKEN", personPrepares: 1},
	{name: "b2: user keys, canonical secretEnv file missing, envPreserved", keys: userKeys, injected: injectedKeys, envPreserved: true,
		secretEnv: ciDriftCanonical, keyPrepares: 1, personPrepares: 1},
	{name: "c: custom file holds every server key", keys: userKeys, injected: injectedKeys,
		secretEnv: "secrets.env", secretFile: map[string]string{"API_TOKEN": "local"}, keyPrepares: 1, personPrepares: 1},
	{name: "c: canonical file holds every server key", keys: userKeys, injected: injectedKeys,
		secretEnv: ciDriftCanonical, secretFile: map[string]string{"API_TOKEN": "local"}, keyPrepares: 1, personPrepares: 1},
	{name: "d: only platform-injected keys", keys: []string{}, injected: injectedKeys,
		keyPrepares: 1, personPrepares: 1},
	{name: "e: no secret keys", keys: []string{}, injected: []string{},
		keyPrepares: 1, personPrepares: 1},
	{name: "f: file holds a new key and some server keys, envPreserved", keys: twoUserKeys, injected: injectedKeys, envPreserved: true,
		secretEnv: "secrets.env", secretFile: map[string]string{"API_TOKEN": "local", "NEW_KEY": "new"},
		keyPrepares: 1, personPrepares: 1, keyReports: []string{"OTHER_TOKEN"}},
	{name: "f: file holds a new key and some server keys", keys: twoUserKeys, injected: injectedKeys,
		secretEnv: "secrets.env", secretFile: map[string]string{"API_TOKEN": "local", "NEW_KEY": "new"},
		keyStop: "OTHER_TOKEN", personPrepares: 1},
}

// TestCIDriftMatrix is the criterion 10 test: every row in both modes,
// with the drift decision and the preparation count asserted apart.
func TestCIDriftMatrix(t *testing.T) {
	for _, row := range ciDriftRows {
		for _, mode := range []string{"deploy key", "person"} {
			t.Run(row.name+"/"+mode, func(t *testing.T) {
				valueStatus, wantPrepares := 403, row.keyPrepares
				if mode == "person" {
					valueStatus, wantPrepares = 200, row.personPrepares
				}
				run := runCIDriftRow(t, row, valueStatus)
				if run.drift != row.wantDrift {
					t.Errorf("drift gate stopped = %v, want %v (err: %v)", run.drift, row.wantDrift, run.err)
				}
				if run.prepares != wantPrepares {
					t.Errorf("preparation requests = %d, want %d (err: %v)", run.prepares, wantPrepares, run.err)
				}
				if wantPrepares == 1 && run.err != nil {
					t.Errorf("the deploy failed after the preparation: %v", run.err)
				}
				if mode == "deploy key" && !row.wantDrift && wantPrepares == 0 {
					if run.err == nil || !strings.Contains(run.err.Error(), row.keyStop) {
						t.Errorf("err = %v, want a refusal naming %q", run.err, row.keyStop)
					}
				}
				if mode == "deploy key" {
					for _, k := range row.keyReports {
						if !strings.Contains(run.output, k) {
							t.Errorf("the run does not name the server-only key %s:\n%s", k, run.output)
						}
					}
				}
			})
		}
	}
}

// ciDriftApp is the server's app; ciDriftYAML is a pulled yaml of the
// same app, so the yaml section of the drift report has no blocking
// drift and only the secret side decides.
var ciDriftApp = map[string]any{
	"id": guardAppID, "name": "demo", "deployType": "cli", "replicas": 1,
	"servicePortMappings": []any{map[string]any{"port": 3000}},
}

const ciDriftYAML = "app: demo\nid: " + guardAppID + "\ncid: k1\naid: acc1\ndeployType: cli\nreplicas: 1\nservicePortMappings:\n  - port: 3000\n"

// ciDriftRequiresYAML links the database whose credential the platform
// injects as DATABASE_URL (requires.<alias>.env maps a credential field
// to an env var name); rows with a platform-injected key carry it on
// both sides, as a real app does.
const ciDriftRequiresYAML = "requires:\n  db:\n    id: pg1\n    type: postgresql\n    env:\n      uri: DATABASE_URL\n"

var ciDriftRequires = map[string]any{
	"db": map[string]any{"id": "pg1", "type": "postgresql", "env": map[string]string{"uri": "DATABASE_URL"}},
}

// ciDriftState is namesOnlyState with ciDriftApp as the app, and the
// database link when the platform injects a key.
func ciDriftState(t *testing.T, keys, injected []string, caps string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(namesOnlyState(keys, injected, caps)), &m); err != nil {
		t.Fatal(err)
	}
	m["app"] = ciDriftApp
	if len(injected) > 0 {
		m["requires"] = ciDriftRequires
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type ciDriftRun struct {
	drift    bool
	prepares int
	err      error
	output   string
}

// runCIDriftRow runs one deploy for row with the value read answering
// valueStatus.
func runCIDriftRow(t *testing.T, row ciDriftRow, valueStatus int) ciDriftRun {
	t.Helper()
	caps := `{"decideOnly":false,"envPreserved":false}`
	if row.envPreserved {
		caps = `{"decideOnly":false,"envPreserved":true}`
	}
	values := map[string]string{}
	for _, k := range append(append([]string{}, row.keys...), row.injected...) {
		values[k] = fixtureStoredValue
	}
	fake := &secretNamesFake{t: t, valueStatus: valueStatus, values: values,
		stateBody: ciDriftState(t, row.keys, row.injected, caps)}
	srv := fake.serve(guardAppID)
	setupDeployTestEnv(t, srv.URL)
	t.Setenv("RUNOS_SCOPED", "")
	os.Unsetenv("RUNOS_SCOPED")

	yaml := ciDriftYAML
	if len(row.injected) > 0 {
		yaml += ciDriftRequiresYAML
	}
	if row.secretEnv != "" {
		yaml += "secretEnv: " + row.secretEnv + "\n"
	}
	yamlPath := writeDeployFixture(t, yaml)
	if row.secretFile != nil {
		name := row.secretEnv
		if name == "" {
			name = ciDriftCanonical
		}
		var b strings.Builder
		for k, v := range row.secretFile {
			b.WriteString(k + "=" + v + "\n")
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(yamlPath), name), []byte(b.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}

	c := newDeployTestCmd()
	if err := c.Flags().Set("config", yamlPath); err != nil {
		t.Fatal(err)
	}
	var runErr error
	var stdout string
	stderr := captureStderr(t, func() {
		stdout = captureStdout(t, func() { runErr = runDeploy(c, nil) })
	})
	if valueStatus != 200 && strings.Contains(stdout+stderr, fixtureStoredValue) {
		t.Errorf("names-only output carries a secret value")
	}
	if strings.Contains(stdout+stderr, "[y/N]") {
		t.Errorf("a run without a terminal prompted:\n%s%s", stdout, stderr)
	}
	out := stdout + stderr
	if runErr != nil {
		out += runErr.Error()
	}
	return ciDriftRun{
		drift:    runErr != nil && strings.Contains(runErr.Error(), "upstream drift detected"),
		prepares: fake.count(isPrepareRoute),
		err:      runErr,
		output:   out,
	}
}
