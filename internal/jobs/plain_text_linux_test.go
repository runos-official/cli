package jobs

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/runos-official/cli/internal/testterminal"
)

// followOnce prints one poll of a failed job whose texts hold control characters.
func followOnce(t *testing.T, w io.Writer) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(WorkItemLogsResponse{WorkItemID: "i1", Logs: []WorkItemLog{
			{ID: "l1", WorkItemID: "i1", Message: "one\rtwo\x1b[2Kthree \x1b[31mred\n"},
		}})
	}))
	t.Cleanup(srv.Close)
	svc := &Service{baseURL: srv.URL, httpClient: srv.Client(), token: "t"}
	job := &JobStatus{ID: "j1", Status: "failed", Error: "four\rfive"}
	items := []WorkItem{{ID: "i1", Name: "Build", Status: "failed", StepNumber: 1, RawResult: json.RawMessage(`"six\rseven"`)}}
	EmitFollowDeltasWithLogs(w, svc, "j1", job, items, NewFollowState())
}

func TestFollowOnATerminalIsPlainText(t *testing.T) {
	got := testterminal.Record(t, func(terminal *os.File) { followOnce(t, terminal) })
	want := `job j1: failed: four\rfive` + "\n" +
		`step 1 Build: failed (six\rseven)` + "\n" +
		`  one\rtwo\x1b[2Kthree ` + "\x1b[31mred\x1b[0m\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFollowInAFileStaysAsItIs(t *testing.T) {
	var got bytes.Buffer
	followOnce(t, &got)
	want := "job j1: failed: four\rfive\nstep 1 Build: failed (six\rseven)\n  one\rtwo\x1b[2Kthree \x1b[31mred\n"
	if got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}
}
