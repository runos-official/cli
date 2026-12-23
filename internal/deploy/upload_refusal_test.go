package deploy

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FCR 2629: a server can repeat the upload address or the token in its refusal, and the CLI printed the
// body as it came.
func TestARefusedUploadShowsNoSecret(t *testing.T) {
	const (
		path  = "path-marker-0123456789"
		query = "query-marker-0123456789"
		once  = "upload-marker-0123456789"
	)
	for _, row := range []struct{ name, body, keeps string }{
		{"the address", `{"error":"no upload at URL","code":"deploy.upload_refused"}`, `"code":"deploy.upload_refused"`},
		{"the path and the query", `{"error":"no upload at /upload/` + path + `?signature=` + query + `","code":"deploy.upload_refused"}`, `"code":"deploy.upload_refused"`},
		{"a part of the path", `{"code":"x","detail":{"tried":["` + path + `"],"n":12345678901234567890}}`, `"n":12345678901234567890`},
		{"the token", `{"error":"Bearer ` + once + ` is used","code":"x"}`, "is used"},
		{"a field for a secret", `{"code":"x","token":"other-marker","upload_url":"https://x.example.test/other-marker"}`, `"code":"x"`},
		{"a page and not JSON", `<p>` + once + ` at URL</p>`, "<p>"},
	} {
		t.Run(row.name, func(t *testing.T) {
			var address string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(strings.ReplaceAll(row.body, "URL", address)))
			}))
			defer srv.Close()
			address = srv.URL + "/upload/" + path + "?signature=" + query
			err := NewService(srv.URL, "tok", "c1", "a1").UploadTarball(address, once, strings.NewReader("x"))
			var refused *APIError
			if !errors.As(err, &refused) || refused.StatusCode != http.StatusForbidden {
				t.Fatalf("err = %v, want the typed 403", err)
			}
			if strings.Contains(err.Error(), "marker") || !strings.Contains(err.Error(), row.keeps) {
				t.Errorf("a secret is shown, or %q is lost: %v", row.keeps, err)
			}
		})
	}
}

// A refusal without a secret stays as the server sent it.
func TestAnOrdinaryUploadRefusalIsUnchanged(t *testing.T) {
	const body = `{ "error": "the upload is closed",  "code": "deploy.upload_closed" }`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	err := NewService(srv.URL, "tok", "c1", "a1").UploadTarball("/upload/abc", "t", strings.NewReader("x"))
	if err == nil || err.Error() != "API error (409): "+body {
		t.Errorf("err = %v, want the body as it came", err)
	}
}
