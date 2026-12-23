package procedures

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/api"
)

// FCR 2017: a server without the Procedure routes answers a bare 404, and the error did not say
// whether the cluster, the Procedure or the feature was missing.
func TestABare404SaysThatTheServerHasNoProcedures(t *testing.T) {
	const missing = "This RunOS server does not offer Procedures"
	for _, tc := range []struct {
		body string
		code int
		want bool
	}{
		{"<pre>Cannot GET /acc-1/abc/procedures</pre>", http.StatusNotFound, true},
		{"", http.StatusNotFound, true},
		{`{"error":"Cluster 'abc' not found"}`, http.StatusNotFound, false},
		{"", http.StatusBadGateway, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.code)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := (&Client{api: api.NewClient(srv.URL), aid: "acc-1", token: "t"}).Catalog("abc")
		srv.Close()
		if err == nil || strings.Contains(err.Error(), missing) != tc.want || !strings.Contains(err.Error(), "HTTP ") {
			t.Errorf("%d %q: %v", tc.code, tc.body, err)
		}
	}
}
