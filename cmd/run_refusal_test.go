package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// A 409 has more than one cause, so `runos run` shows the sentence of the server (FCR 738).
func TestRunShowsTheMessageOfAConflict(t *testing.T) {
	const (
		inFlight = "A runos run is already in progress for app app01 (jobId=job-7). Wait for it to finish before starting another."
		held     = "The app is being deleted."
	)
	for _, row := range []struct{ name, body, want string }{
		{"a run in flight", `{"error":"` + inFlight + `","inFlightJobId":"job-7","traceId":"t1"}`, "failed to trigger run: " + inFlight + " (HTTP 409)"},
		{"another cause", `{"error":"` + held + `","code":"app.held"}`, "failed to trigger run: " + held + " (HTTP 409, app.held)"},
	} {
		t.Run(row.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/run") {
					w.WriteHeader(http.StatusConflict)
					_, _ = io.WriteString(w, row.body)
					return
				}
				_, _ = io.WriteString(w, `{"id":"app01","deployType":"vcs"}`)
			}))
			defer srv.Close()
			isolateConfigEnv(t)
			t.Setenv("RUNOS_API_URL", srv.URL)
			t.Setenv("RUNOS_API_KEY", "test-key")
			t.Setenv("RUNOS_ACCOUNT_ID", "acc-1")

			c := &cobra.Command{}
			c.Flags().Bool("json", false, "")
			c.Flags().Bool("yes", true, "")
			c.Flags().String("app", "app01", "")
			c.Flags().String("cid", "c1", "")
			c.Flags().String("sha", strings.Repeat("a", 40), "")
			err := runRun(c, []string{"true"})
			if err == nil || err.Error() != row.want {
				t.Errorf("err = %v\nwant  %s", err, row.want)
			}
		})
	}
}
