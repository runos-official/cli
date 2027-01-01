package localsignin

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
)

// Outcome is how a sign-in ended, for the last page in the browser.
type Outcome int

// The outcomes of a sign-in.
const (
	// Redeemed means that the code gave a sign-in. The terminal can still ask about another
	// person, so the page does not say "signed in".
	Redeemed Outcome = iota + 1
	// Failed means that the sign-in did not finish.
	Failed
	// Denied means that the person did not approve.
	Denied
)

func (o Outcome) text() string {
	switch o {
	case Redeemed:
		return "Go back to your terminal. You can close this page."
	case Denied:
		return "You did not approve this sign-in. Go back to your terminal."
	}
	return "The sign-in did not finish. Your terminal shows what went wrong."
}

const pageStyle = "body{font-family:system-ui,sans-serif;margin:4rem auto;max-width:32rem;padding:0 1rem;line-height:1.5}"

// contentPolicy allows the one inline style of the page and nothing else.
var contentPolicy = func() string {
	sum := sha256.Sum256([]byte(pageStyle))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) +
		"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}()

// secure sets the headers of every answer. No answer may be kept, and no address may travel on in
// a Referer.
func secure(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", contentPolicy)
}

// writePage writes a whole page and sends it at once. head adds to the head of the page.
func writePage(w http.ResponseWriter, head, text string) {
	page := `<!doctype html><html lang="en"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1">` + head +
		`<title>RunOS CLI sign-in</title><style>` + pageStyle + `</style></head><body><p>` + text + `</p></body></html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(page)))
	_, _ = io.WriteString(w, page)
	// With the length set and the bytes sent, a close of the server does not cut the page.
	_ = http.NewResponseController(w).Flush()
}

// writeWaitingPage writes the page that loads itself again. It needs no script.
func writeWaitingPage(w http.ResponseWriter) {
	writePage(w, `<meta http-equiv="refresh" content="1">`, "Finishing the sign-in")
}
