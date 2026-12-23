package manifest

import (
	"fmt"
	"io"
	"net/http"

	"github.com/runos-official/cli/internal/api"
)

// StatusError is an answer of the API other than 200 to a request for the
// command list or its version.
type StatusError struct {
	// Status is the HTTP status.
	Status int
	// Message is the server's own text, or "" when it gave none.
	Message string
}

// newStatusError reads the server's text from a refused response.
func newStatusError(resp *http.Response) *StatusError {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	result := api.Result{StatusCode: resp.StatusCode, Body: body}
	return &StatusError{Status: resp.StatusCode, Message: result.ErrorMessage()}
}

func (e *StatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("unexpected status: %d", e.Status)
	}
	return fmt.Sprintf("unexpected status: %d (%s)", e.Status, e.Message)
}

// Is makes a 401 match ErrNotAuthenticated.
func (e *StatusError) Is(target error) bool {
	return target == ErrNotAuthenticated && e.Status == http.StatusUnauthorized
}
