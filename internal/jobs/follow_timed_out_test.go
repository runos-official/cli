package jobs

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A job in state timed_out is final on the server. A follow that kept polling would wait out
// its whole limit, and a delete result would never be read.
func TestFollowEndsAtOnceOnATimedOutJob(t *testing.T) {
	const jobID = "55555555-5555-4555-8555-555555555555"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/jobs/" + jobID:
			_, _ = writer.Write([]byte(`{"id":"` + jobID + `","status":"timed_out","error":"no answer in time","result":{"kept":1}}`))
		case "/jobs/" + jobID + "/workitems":
			_, _ = writer.Write([]byte(`{"jobId":"` + jobID + `","workItems":[]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var progress bytes.Buffer
	final, err := FollowJobWithServiceToWriterResult(ctx,
		&Service{baseURL: server.URL, httpClient: server.Client(), token: "test-token"}, jobID, &progress)

	if err == nil || !strings.Contains(err.Error(), "job timed out: no answer in time") {
		t.Fatalf("error = %v, want the timed out job", err)
	}
	if final == nil || !final.IsTerminal() || len(final.RawResult) == 0 {
		t.Fatalf("the final job and its result must come back: %#v", final)
	}
}
