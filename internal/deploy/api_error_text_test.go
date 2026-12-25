package deploy

import "testing"

// FCR 738: the deploy commands printed the JSON envelope of a refusal, not the sentence in it.
func TestAPIErrorShowsTheMessageOfTheServer(t *testing.T) {
	for _, row := range []struct {
		name, body, want string
		status           int
	}{
		{"message", `{"error":"The cluster has no registry.","traceId":"t1"}`, "The cluster has no registry. (HTTP 400)", 400},
		{"message and code", `{"error":"The upload is closed.","code":"deploy.upload_closed"}`, "The upload is closed. (HTTP 409, deploy.upload_closed)", 409},
		{"a code without a message", `{"code":"authz.cannot_provision"}`, `API error (403): {"code":"authz.cannot_provision"}`, 403},
		{"not JSON", "<html>bad gateway</html>", "API error (502): <html>bad gateway</html>", 502},
		{"an error that is no text", `{"error":{"code":"x"}}`, `API error (500): {"error":{"code":"x"}}`, 500},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := (&APIError{StatusCode: row.status, Body: []byte(row.body)}).Error(); got != row.want {
				t.Errorf("text = %q, want %q", got, row.want)
			}
		})
	}
}
