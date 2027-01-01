/*
Package roidfixture holds the parts of a fake identity service that more than one test package
uses: the check of a proof and the local sign-in steps (a browser that returns to this computer).
It does not import internal/roidauth, so the tests of that package can use it. Test support only.
*/
package roidfixture

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// proofHeader carries the proof of possession of the install key.
const proofHeader = "X-RunOS-Proof"

// Proofs checks the proofs of one fake service, and takes each proof once. The zero value is ready.
type Proofs struct {
	mu   sync.Mutex
	seen map[string]bool
}

// Check verifies the proof of r like roid does: the key, the purpose, the subject, the method, the
// target on origin, the age, the signature and the single use.
func (c *Proofs) Check(r *http.Request, origin, purpose, subject, thumbprint string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get(proofHeader))
	if err != nil {
		return false
	}
	var p struct {
		PublicKey []byte
		Purpose   string
		Subject   string
		Method    string
		Target    string
		IssuedAt  int64
		ID        string
		Signature []byte
	}
	if json.Unmarshal(raw, &p) != nil || len(p.PublicKey) != ed25519.PublicKeySize {
		return false
	}
	h := sha256.Sum256(p.PublicKey)
	if base64.RawURLEncoding.EncodeToString(h[:]) != thumbprint || p.Purpose != purpose || p.Subject != subject {
		return false
	}
	// FPL321 c5: the proof names this request, with the origin of the service and never the Host header.
	if p.Method != r.Method || p.Target != origin+r.URL.EscapedPath() {
		return false
	}
	msg := "runos-proof-v2\x00" + p.Purpose + "\x00" + p.Subject + "\x00" + p.Method + "\x00" + p.Target +
		"\x00" + strconv.FormatInt(p.IssuedAt, 10) + "\x00" + p.ID
	if !ed25519.Verify(p.PublicKey, []byte(msg), p.Signature) {
		return false
	}
	if d := time.Since(time.Unix(p.IssuedAt, 0)); d > time.Minute || d < -time.Minute {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := thumbprint + "\x00" + p.Target + "\x00" + p.ID
	if p.ID == "" || c.seen[key] {
		return false
	}
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	c.seen[key] = true
	return true
}
