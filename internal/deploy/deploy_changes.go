package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Change is one entry of the change list that the app's preparation
// route answers (FPL646 contract B). The CLI decides nothing from it:
// it only shows what the server decided.
type Change struct {
	Kind       string `json:"kind"`
	Target     string `json:"target"`
	Change     string `json:"change"`
	Permission string `json:"permission"`
	Decision   string `json:"decision"`
	Code       string `json:"code,omitempty"`
}

// ChangesRefusedCode is the code of a real preparation that the server
// refused because at least one change is refused (contract C).
const ChangesRefusedCode = "deploy.changes_refused"

// permissionLabels maps each action id of FPL646 contract A to its
// Console label. The table names; it never decides. A test holds it
// equal to the contract.
var permissionLabels = map[string]string{
	"apps.deploy":          "Deploy",
	"apps.domains.manage":  "Manage domains",
	"apps.services.link":   "Link services",
	"apps.services.create": "Create dependent services",
}

// appScopedActions holds every app-scoped action id of contract A. Only
// these are granted on the app's grant; every other permission a change
// can need (a service's own action, a cluster action) has its own scope.
var appScopedActions = map[string]bool{
	"apps.deploy":          true,
	"apps.domains.manage":  true,
	"apps.services.link":   true,
	"apps.services.create": true,
	"apps.clusterDomain":   true,
}

// PermissionLabel returns the Console label of an action id, or "" for
// an action that contract A does not name.
func PermissionLabel(action string) string {
	return permissionLabels[action]
}

// permissionRequiredCode is the refusal a grant can lift (contract B).
const permissionRequiredCode = "authz.permission_required"

// refusalNotes explains the contract B refusals that no grant lifts.
var refusalNotes = map[string]string{
	"deploy.domain_in_use":      "the name is already attached to another app in this account; no permission changes that",
	"deploy.domain_unavailable": "the name is not available; no permission changes that",
	"deploy.domain_invalid":     "the name is not a valid domain name; correct it in runos.yaml",
	"deploy.change_unsupported": "this server cannot apply this change for this credential; no permission changes that",
}

// appGrantHint says how an app-scoped permission is granted.
const appGrantHint = "An account administrator grants an app permission by adding it to this credential's grant on the app: in the Console grant editor, or with `runos access grants create --action <action id>`."

// WriteRefusedChanges writes every refused change in changes, each with
// the Console label and the action id of its permission and the
// refusal code, plus what the code means when no grant lifts it. Then,
// only for authz.permission_required refusals, how the permission is
// granted: on the app's grant for an app-scoped id, on its own scope
// otherwise. It writes nothing when no change is refused.
func WriteRefusedChanges(w io.Writer, changes []Change) {
	var refused []Change
	for _, c := range changes {
		if c.Decision != "permit" {
			refused = append(refused, c)
		}
	}
	if len(refused) == 0 {
		return
	}
	fmt.Fprintln(w, "Refused changes:")
	appGrant := false
	var otherScope []string
	for _, c := range refused {
		permission := c.Permission
		if label := PermissionLabel(c.Permission); label != "" {
			permission = fmt.Sprintf("%q (%s)", label, c.Permission)
		}
		code := c.Code
		if code == "" {
			code = "no code given"
		}
		line := fmt.Sprintf("  - %s %s (%s): permission %s, refused: %s", c.Kind, c.Target, c.Change, permission, code)
		if note := refusalNotes[c.Code]; note != "" {
			line += "; " + note
		}
		fmt.Fprintln(w, line)
		if c.Code != permissionRequiredCode {
			continue
		}
		if appScopedActions[c.Permission] {
			appGrant = true
		} else if !slices.Contains(otherScope, c.Permission) {
			otherScope = append(otherScope, c.Permission)
		}
	}
	if appGrant {
		fmt.Fprintln(w, appGrantHint)
	}
	if len(otherScope) > 0 {
		fmt.Fprintf(w, "%s is granted on its own scope (the cluster or the service), not on the app's grant.\n", strings.Join(otherScope, ", "))
	}
}

// requestSetTargets are the config fields that the server lists
// whenever the request carries them, changed or not, because their
// current values live in the cluster (FPL646 decision 4274).
var requestSetTargets = map[string]bool{
	"customEnvVars":       true,
	"customSecretEnvVars": true,
	"secretFiles":         true,
	"buildArgs":           true,
}

// requestSetHeading introduces the fields the request sets.
const requestSetHeading = "Set by this request (listed whenever the request carries them, changed or not):"

// isRequestSet reports whether c is a request-set field, not a detected
// change.
func isRequestSet(c Change) bool {
	return c.Kind == "config" && (c.Change == "update" && requestSetTargets[c.Target] || clearsSecretFiles(c))
}

// clearsSecretFiles reports whether c is the clear that an empty secretFiles list asks for. The
// server answers it without a look at the stored files, so it is no detected change (FCR 2924).
func clearsSecretFiles(c Change) bool {
	return c.Target == "secretFiles" && c.Change == "remove"
}

// WriteDecision writes a dry run's answer as text: one line per detected
// change, then the fields the request sets, the refused changes
// (WriteRefusedChanges), each note on its own line, and the decision.
func WriteDecision(w io.Writer, d *DeployDecision) {
	var detected, requestSet []Change
	for _, c := range d.Changes {
		if isRequestSet(c) {
			requestSet = append(requestSet, c)
		} else {
			detected = append(detected, c)
		}
	}
	if len(detected) == 0 {
		fmt.Fprintln(w, "Changes: none")
	} else {
		fmt.Fprintln(w, "Changes:")
		for _, c := range detected {
			fmt.Fprintf(w, "  %-20s %-30s %-7s %s\n", c.Kind, c.Target, c.Change, c.Decision)
		}
	}
	if len(requestSet) > 0 {
		fmt.Fprintln(w, requestSetHeading)
		for _, c := range requestSet {
			verb := "set"
			if clearsSecretFiles(c) {
				verb = "clear"
			}
			fmt.Fprintf(w, "  %-20s %-30s %-7s %s\n", c.Kind, c.Target, verb, c.Decision)
		}
	}
	WriteRefusedChanges(w, d.Changes)
	for _, note := range d.Notes {
		fmt.Fprintf(w, "Note: %s\n", note)
	}
	fmt.Fprintf(w, "Decision: %s\n", d.Decision)
}

// ChangesRefusedError is a real preparation that the server refused
// with 403 deploy.changes_refused. Its text is the refusal list of
// WriteRefusedChanges. It unwraps to the server's *APIError, so --json
// keeps the server's code and changes unchanged.
type ChangesRefusedError struct {
	API     *APIError
	Changes []Change
}

// Error renders the server's message and the refused changes.
func (e *ChangesRefusedError) Error() string {
	var b strings.Builder
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(e.API.Body, &body)
	msg := body.Error
	if msg == "" {
		msg = "the server refused changes in this deploy"
	}
	fmt.Fprintf(&b, "%s (%d %s)\n", msg, e.API.StatusCode, ChangesRefusedCode)
	WriteRefusedChanges(&b, e.Changes)
	return strings.TrimRight(b.String(), "\n")
}

// Unwrap returns the server's *APIError.
func (e *ChangesRefusedError) Unwrap() error { return e.API }

// changesRefused returns the typed refusal when err is a 403 with code
// deploy.changes_refused and a change list, and nil otherwise.
func changesRefused(err error) *ChangesRefusedError {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		return nil
	}
	var body struct {
		Code    string   `json:"code"`
		Changes []Change `json:"changes"`
	}
	if json.Unmarshal(apiErr.Body, &body) != nil || body.Code != ChangesRefusedCode || len(body.Changes) == 0 {
		return nil
	}
	return &ChangesRefusedError{API: apiErr, Changes: body.Changes}
}
