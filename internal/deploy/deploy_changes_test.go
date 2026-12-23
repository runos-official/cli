package deploy

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// The CLI's label table holds exactly the four labelled permissions of
// contract A, each with its Console label, and its app-scope set holds
// every app-scoped id of contract A (ruling on question 453: one table
// in the CLI, with a test against the contract).
func TestPermissionLabelsMatchContractA(t *testing.T) {
	var contract []struct {
		Label  string `json:"label"`
		Action string `json:"action"`
		Scope  string `json:"scope"`
	}
	if err := json.Unmarshal(contractC(t, "contract_a_actions.json"), &contract); err != nil {
		t.Fatal(err)
	}
	var wantLabelled, gotLabelled, wantApp, gotApp []string
	for _, row := range contract {
		if row.Scope == "app" {
			wantApp = append(wantApp, row.Action)
		}
		if row.Label == "" {
			continue
		}
		wantLabelled = append(wantLabelled, row.Action)
		if label := PermissionLabel(row.Action); label != row.Label {
			t.Errorf("PermissionLabel(%q) = %q, want %q", row.Action, label, row.Label)
		}
	}
	for action := range permissionLabels {
		gotLabelled = append(gotLabelled, action)
	}
	for action := range appScopedActions {
		gotApp = append(gotApp, action)
	}
	for _, pair := range [][2][]string{{gotLabelled, wantLabelled}, {gotApp, wantApp}} {
		sort.Strings(pair[0])
		sort.Strings(pair[1])
		if strings.Join(pair[0], ",") != strings.Join(pair[1], ",") {
			t.Errorf("table action ids = %v, want contract A's %v", pair[0], pair[1])
		}
	}
}

func fixtureChanges(t *testing.T, name string) []Change {
	t.Helper()
	var body struct {
		Changes []Change `json:"changes"`
	}
	if err := json.Unmarshal(contractC(t, name), &body); err != nil {
		t.Fatal(err)
	}
	return body.Changes
}

// Criterion 3: a refusal with two refused changes (link and create)
// names both, each with its Console label and action id, then the line
// on how the permission is granted.
func TestWriteRefusedChangesNamesEveryRefusal(t *testing.T) {
	var b bytes.Buffer
	WriteRefusedChanges(&b, fixtureChanges(t, "decide_refuse.json"))
	out := b.String()
	for _, want := range []string{
		"service.link", "cache", `"Link services"`, "apps.services.link",
		"service.create", "queue", `"Create dependent services"`, "apps.services.create",
		"authz.permission_required",
		"runos access grants create",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the refusal list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "replicas") {
		t.Errorf("the refusal list names a permitted change:\n%s", out)
	}
}

// Finding 1864: the app-grant line prints only for an authorization
// refusal of an app-scoped permission. A refusal that no grant lifts
// says so, and a permission of another scope is not sent to the app.
func TestWriteRefusedChangesGuidanceFollowsCodeAndScope(t *testing.T) {
	domainUnavailable := Change{Kind: "domain", Target: "shop.example.com", Change: "add", Permission: "apps.domains.manage", Decision: "refuse", Code: "deploy.domain_unavailable"}
	domainInUse := Change{Kind: "domain", Target: "www.example.com", Change: "add", Permission: "apps.domains.manage", Decision: "refuse", Code: "deploy.domain_in_use"}
	domainInvalid := Change{Kind: "domain", Target: "bad..name", Change: "add", Permission: "apps.domains.manage", Decision: "refuse", Code: "deploy.domain_invalid"}
	unsupported := Change{Kind: "service.reconfigure", Target: "db", Change: "update", Permission: "services.postgresql.update", Decision: "refuse", Code: "deploy.change_unsupported"}
	link := Change{Kind: "service.link", Target: "cache", Change: "add", Permission: "apps.services.link", Decision: "refuse", Code: "authz.permission_required"}
	provision := Change{Kind: "buildConfig.provision", Target: "buildConfig", Change: "add", Permission: "clusters.ensureDeploymentReady.create", Decision: "refuse", Code: "authz.permission_required"}

	const appGrant = "runos access grants create"
	const otherScope = "not on the app"
	rows := []struct {
		name               string
		changes            []Change
		wantAppGrant       bool
		wantOtherScope     bool
		wantInLine, absent []string
	}{
		{"domain only (unavailable)", []Change{domainUnavailable}, false, false, []string{"shop.example.com", "no permission changes that"}, nil},
		{"domain in use and invalid", []Change{domainInUse, domainInvalid}, false, false, []string{"already attached", "not a valid domain name"}, nil},
		{"unsupported change", []Change{unsupported}, false, false, []string{"services.postgresql.update", "no permission changes that"}, nil},
		{"mixed: domain and an authorization refusal", []Change{domainUnavailable, link}, true, false, []string{"shop.example.com", "cache", `"Link services"`}, nil},
		{"authorization refusal outside the app scope", []Change{provision}, false, true, []string{"clusters.ensureDeploymentReady.create"}, nil},
		{"both scopes", []Change{link, provision}, true, true, nil, nil},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			var b bytes.Buffer
			WriteRefusedChanges(&b, row.changes)
			out := b.String()
			if got := strings.Contains(out, appGrant); got != row.wantAppGrant {
				t.Errorf("app grant line printed = %v, want %v:\n%s", got, row.wantAppGrant, out)
			}
			if got := strings.Contains(out, otherScope); got != row.wantOtherScope {
				t.Errorf("other-scope line printed = %v, want %v:\n%s", got, row.wantOtherScope, out)
			}
			for _, want := range row.wantInLine {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			// The real deploy's 403 text uses the same renderer.
			body, _ := json.Marshal(map[string]any{"error": "refused", "code": ChangesRefusedCode, "changes": row.changes})
			err := ExplainAppPrepareRefusal(&APIError{StatusCode: http.StatusForbidden, Body: body})
			if got := strings.Contains(err.Error(), appGrant); got != row.wantAppGrant {
				t.Errorf("403 text: app grant line printed = %v, want %v:\n%s", got, row.wantAppGrant, err)
			}
		})
	}
}

func TestWriteRefusedChangesUnknownActionPrintsTheIDAlone(t *testing.T) {
	var b bytes.Buffer
	WriteRefusedChanges(&b, []Change{{Kind: "service.reconfigure", Target: "db", Change: "update",
		Permission: "services.postgresql.update", Decision: "refuse", Code: "deploy.change_unsupported"}})
	out := b.String()
	if !strings.Contains(out, "services.postgresql.update") || !strings.Contains(out, "deploy.change_unsupported") {
		t.Errorf("the line lacks the action id or the code:\n%s", out)
	}
	if strings.Contains(out, `""`) {
		t.Errorf("an unknown action prints an empty label:\n%s", out)
	}
}

func TestWriteChangePlanListsEveryChangeAndNote(t *testing.T) {
	decision := &DeployDecision{Decision: "refuse", Changes: fixtureChanges(t, "decide_refuse.json"),
		Notes: []string{"Upload readiness was not checked.", "The build configuration was not checked."}}
	var b bytes.Buffer
	WriteDecision(&b, decision)
	out := b.String()
	for _, want := range []string{"replicas", "cache", "queue", "permit", "refuse",
		"Upload readiness was not checked.\n", "The build configuration was not checked.\n", "Decision: refuse"} {
		if !strings.Contains(out, want) {
			t.Errorf("the plan lacks %q:\n%s", want, out)
		}
	}
	// Finding 1865: a request-set field is listed apart from the changes.
	changes, requestSet, ok := strings.Cut(out, requestSetHeading)
	if !ok {
		t.Fatalf("the plan has no request-set section:\n%s", out)
	}
	if strings.Contains(changes, "customEnvVars") {
		t.Errorf("customEnvVars is listed as a detected change:\n%s", out)
	}
	if !strings.Contains(requestSet, "customEnvVars") {
		t.Errorf("customEnvVars is missing from the request-set section:\n%s", out)
	}
	if !strings.Contains(changes, "replicas") {
		t.Errorf("a field that differs (replicas) is not under Changes:\n%s", out)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), "Decision: refuse") {
		t.Errorf("the decision is not the last line:\n%s", out)
	}

	var none bytes.Buffer
	WriteDecision(&none, &DeployDecision{Decision: "permit", Changes: fixtureChanges(t, "decide_permit.json")})
	if strings.Contains(none.String(), "Note") {
		t.Errorf("a decision without notes prints a note:\n%s", none.String())
	}
	if strings.Contains(none.String(), "runos access grants create") {
		t.Errorf("a permitted plan prints the grant line:\n%s", none.String())
	}
}

// Criterion 4: a real deploy's 403 deploy.changes_refused becomes the
// typed refusal, whose text is the same list and which still unwraps
// to the server's *APIError for --json.
func TestExplainAppPrepareRefusalRendersChangesRefused(t *testing.T) {
	apiErr := &APIError{StatusCode: http.StatusForbidden, Body: contractC(t, "prepare_changes_refused.json")}
	err := ExplainAppPrepareRefusal(apiErr)
	var refused *ChangesRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want *ChangesRefusedError", err)
	}
	if len(refused.Changes) != 3 {
		t.Errorf("Changes = %+v, want the fixture's three", refused.Changes)
	}
	var unwrapped *APIError
	if !errors.As(err, &unwrapped) || unwrapped != apiErr {
		t.Errorf("the refusal does not unwrap to the server's *APIError")
	}
	var list bytes.Buffer
	WriteRefusedChanges(&list, refused.Changes)
	if !strings.Contains(err.Error(), strings.TrimRight(list.String(), "\n")) {
		t.Errorf("the error text is not the shared list:\n%s\nwant it to contain:\n%s", err.Error(), list.String())
	}
	if strings.Contains(err.Error(), "API error (403)") {
		t.Errorf("the error text repeats the raw body:\n%s", err.Error())
	}
}

// A 403 with another code, or a changes_refused body with no list, is
// not rendered as a list.
func TestExplainAppPrepareRefusalOtherRefusalsStayAsTheyWere(t *testing.T) {
	for _, body := range []string{
		`{"error":"denied","code":"authz.permission_required"}`,
		`{"error":"denied","code":"deploy.changes_refused"}`,
	} {
		err := ExplainAppPrepareRefusal(&APIError{StatusCode: http.StatusForbidden, Body: []byte(body)})
		var refused *ChangesRefusedError
		if errors.As(err, &refused) {
			t.Errorf("body %s became a change list refusal", body)
		}
	}
}

// FCR 2924: the server lists these fields because the request holds them, not because they differ.
func TestThePlanListsWhatTheRequestSetsApartFromTheChanges(t *testing.T) {
	config := func(target, change string) Change {
		return Change{Kind: "config", Target: target, Change: change, Decision: "permit"}
	}
	var b bytes.Buffer
	WriteDecision(&b, &DeployDecision{Decision: "permit", Changes: []Change{
		config("replicas", "update"), config("healthCheckPath", "remove"),
		config("customEnvVars", "update"), config("customSecretEnvVars", "update"),
		config("buildArgs", "update"), config("secretFiles", "update"), config("secretFiles", "remove"),
	}})
	changes, requestSet, ok := strings.Cut(b.String(), requestSetHeading)
	if !ok || strings.Contains(requestSetHeading, "runos.yaml") {
		t.Fatalf("heading %q in:\n%s", requestSetHeading, b.String())
	}
	for target, verbs := range map[string][]string{"replicas": {"update"}, "healthCheckPath": {"remove"}} {
		if !strings.Contains(changes, target) || strings.Contains(requestSet, target) || !strings.Contains(changes, verbs[0]) {
			t.Errorf("%s is not a detected change:\n%s", target, b.String())
		}
	}
	for _, target := range []string{"customEnvVars", "customSecretEnvVars", "buildArgs", "secretFiles"} {
		if strings.Contains(changes, target) || !strings.Contains(requestSet, target) {
			t.Errorf("%s is not listed as set by the request:\n%s", target, b.String())
		}
	}
	if strings.Count(requestSet, " set ") != 4 || strings.Count(requestSet, " clear ") != 1 {
		t.Errorf("want four sets and one clear:\n%s", requestSet)
	}
}
