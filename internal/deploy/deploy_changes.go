package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// PermissionLabel returns the Console label of an action id, or "" for
// an action that contract A does not name.
func PermissionLabel(action string) string {
	return permissionLabels[action]
}

// grantHint is the one line that says how a refused permission is
// granted.
const grantHint = "An account administrator grants a permission by adding it to this credential's grant on the app: in the Console grant editor, or with `runos access grants create --action <action id>`."

// WriteRefusedChanges writes every refused change in changes, each with
// the Console label and the action id of its permission and the
// refusal code, then the line on how a permission is granted. It
// writes nothing when no change is refused.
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
	for _, c := range refused {
		permission := c.Permission
		if label := PermissionLabel(c.Permission); label != "" {
			permission = fmt.Sprintf("%q (%s)", label, c.Permission)
		}
		code := c.Code
		if code == "" {
			code = "no code given"
		}
		fmt.Fprintf(w, "  - %s %s (%s): permission %s, refused: %s\n", c.Kind, c.Target, c.Change, permission, code)
	}
	fmt.Fprintln(w, grantHint)
}

// WriteDecision writes a dry run's answer as text: one line per change,
// the refused changes (WriteRefusedChanges), each note on its own line,
// then the decision.
func WriteDecision(w io.Writer, d *DeployDecision) {
	if len(d.Changes) == 0 {
		fmt.Fprintln(w, "Changes: none")
	} else {
		fmt.Fprintln(w, "Changes:")
		for _, c := range d.Changes {
			fmt.Fprintf(w, "  %-20s %-30s %-7s %s\n", c.Kind, c.Target, c.Change, c.Decision)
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
