package cmd

import (
	"errors"
	"fmt"
	"testing"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
)

func TestAPIErrorStatusCode(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		ok     bool
	}{
		{"deploy.APIError", &deploy.APIError{StatusCode: 403}, 403, true},
		{"apps.APIError", &apps.APIError{StatusCode: 401}, 401, true},
		{"wrapped deploy.APIError", fmt.Errorf("read: %w", &deploy.APIError{StatusCode: 500}), 500, true},
		{"untyped error", errors.New("boom"), 0, false},
		{"nil", nil, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, ok := apiErrorStatusCode(tc.err)
			if status != tc.status || ok != tc.ok {
				t.Errorf("apiErrorStatusCode(%v) = %d, %v; want %d, %v", tc.err, status, ok, tc.status, tc.ok)
			}
		})
	}
}
