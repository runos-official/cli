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

// pageText is what a page says: a heading, one sentence below it, and the sign above it.
type pageText struct{ sign, heading, text string }

func (o Outcome) page() pageText {
	switch o {
	case Redeemed:
		return pageText{signGood, "RunOS CLI sign-in approved", "Go back to your terminal. You can close this page."}
	case Denied:
		return pageText{signNo, "RunOS CLI sign-in denied", "You did not approve this sign-in. Go back to your terminal."}
	}
	return pageText{signBad, "RunOS CLI sign-in failed", "The sign-in did not finish. Your terminal shows what went wrong."}
}

var waitingPage = pageText{signWait, "Finishing the sign-in", "This takes a few seconds."}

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
//
// The page follows the approval page of the Console, where the browser was before. Every part of it
// is fixed text of this package: nothing of the sign-in or of the request goes in.
func writePage(w http.ResponseWriter, head string, p pageText) {
	page := `<!doctype html><html lang="en"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="dark light">` + head +
		`<title>RunOS CLI sign-in</title><style>` + pageStyle + `</style></head><body>` +
		`<header>` + logoMark + `<span>RunOS</span></header>` +
		`<main>` + p.sign + `<h1>` + p.heading + `</h1><p>` + p.text + `</p></main>` +
		`<footer>This page comes from the RunOS CLI on this computer.</footer></body></html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(page)))
	_, _ = io.WriteString(w, page)
	// With the length set and the bytes sent, a close of the server does not cut the page.
	_ = http.NewResponseController(w).Flush()
}

// writeWaitingPage writes the page that loads itself again. It needs no script.
func writeWaitingPage(w http.ResponseWriter) {
	writePage(w, `<meta http-equiv="refresh" content="1">`, waitingPage)
}
