package deploy

import (
	"bytes"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// hiddenInRefusal replaces a secret in the body of a refused upload.
const hiddenInRefusal = "<redacted>"

// shortestUploadSecret is the shortest text of the upload address or token
// that is looked for in a refusal. A shorter one would match plain words.
const shortestUploadSecret = 8

// secretRefusalFields are the fields of a refusal whose value is never
// shown, in lower case without separators.
var secretRefusalFields = []string{"token", "uploadtoken", "uploadurl", "authorization", "signature", "secret", "password"}

// safeUploadRefusal returns the body of a refused upload without the upload
// address and token, which a server can repeat in it (FCR 2629). The address
// holds a credential in its path or its query. The code and the other fields
// stay. A body with no secret in it comes back byte for byte.
func safeUploadRefusal(body []byte, uploadURL, token string) []byte {
	secrets := uploadSecrets(uploadURL, token)
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if dec.Decode(&doc) != nil || dec.More() {
		return []byte(hideSecrets(string(body), secrets))
	}
	safe, changed := safeRefusalValue(doc, secrets)
	if !changed {
		return body
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if enc.Encode(safe) != nil {
		return []byte(`{}`)
	}
	return bytes.TrimSpace(out.Bytes())
}

// uploadSecrets lists what of the upload address and token must not be
// shown: the longest first, so that no part of a longer one stays.
func uploadSecrets(uploadURL, token string) []string {
	found := []string{uploadURL, token}
	if u, err := url.Parse(uploadURL); err == nil {
		found = append(found, u.RequestURI(), u.Path, u.RawQuery)
		for _, values := range u.Query() {
			found = append(found, values...)
		}
		for _, segment := range strings.Split(u.Path, "/") {
			// A short segment is a plain word of the route.
			if len(segment) >= 2*shortestUploadSecret {
				found = append(found, segment)
			}
		}
	}
	found = slices.DeleteFunc(found, func(s string) bool { return len(s) < shortestUploadSecret })
	slices.SortFunc(found, func(a, b string) int { return len(b) - len(a) })
	return found
}

func hideSecrets(text string, secrets []string) string {
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, hiddenInRefusal)
	}
	return text
}

// safeRefusalValue returns v without secrets, and whether it had any.
func safeRefusalValue(v any, secrets []string) (any, bool) {
	changed := false
	switch v := v.(type) {
	case string:
		safe := hideSecrets(v, secrets)
		return safe, safe != v
	case []any:
		for i, item := range v {
			safe, hit := safeRefusalValue(item, secrets)
			v[i], changed = safe, changed || hit
		}
		return v, changed
	case map[string]any:
		safe := make(map[string]any, len(v))
		for name, value := range v {
			kept, hit := safeRefusalValue(value, secrets)
			if slices.Contains(secretRefusalFields, strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(name))) {
				kept, hit = hiddenInRefusal, true
			}
			safe[hideSecrets(name, secrets)], changed = kept, changed || hit || hideSecrets(name, secrets) != name
		}
		return safe, changed
	default:
		return v, false
	}
}
