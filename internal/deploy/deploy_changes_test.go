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

// The CLI's label table holds exactly the four permissions of contract
// A, each with its Console label (ruling on question 453: one table in
// the CLI, with a test against the contract).
func TestPermissionLabelsMatchContractA(t *testing.T) {
	var contract []struct {
		Label  string `json:"label"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(contractC(t, "contract_a_actions.json"), &contract); err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, row := range contract {
		want = append(want, row.Action)
		if label := PermissionLabel(row.Action); label != row.Label {
			t.Errorf("PermissionLabel(%q) = %q, want %q", row.Action, label, row.Label)
		}
	}
	for action := range permissionLabels {
		got = append(got, action)
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("label table action ids = %v, want contract A's %v", got, want)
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
