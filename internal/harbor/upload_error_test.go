package harbor

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FCR 2620: the upload URL is signed, so no error of the upload may print it.
func TestUploadErrorsHideTheUploadURL(t *testing.T) {
	const secret = "signed-marker"
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for name, uploadURL := range map[string]string{
		"transport":   "/cli-deploy/" + secret + "?sig=" + secret,
		"bad request": "/cli-deploy/" + secret + "\x7f",
		"unparseable": "https://upload.example.test/" + secret + "%zz",
		"not https":   "http://upload.example.test/" + secret,
		"no host":     "https:///" + secret,
	} {
		t.Run(name, func(t *testing.T) {
			err := NewService(closed.URL, "token", "acct1", "abc12").UploadContext(uploadURL, "upload-token", strings.NewReader("x"))
			if err == nil {
				t.Fatal("the upload succeeded")
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error prints the upload URL: %v", err)
			}
		})
	}
}
