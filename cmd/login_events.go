package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

/*
How the browser device-code flow reports itself.

It used to write sentences straight to an io.Writer, which is right for a terminal and useless to
anything else. RunOS Desktop runs the CLI and reads its output, so a person clicking Sign In there
got a spinner: no code to type, no address to fall back on when the browser did not open, and no way
to tell "waiting for you" from "hung". The two facts a person needs to complete the sign-in were on
stdout and unreachable.

ONE FLOW, TWO REPORTERS. The state transitions live in roidLoginReporting and are not duplicated;
a second code path for authentication is exactly the thing that drifts and then differs in the one
case nobody tested.
*/
type signInReporter interface {
	/*
	 DeviceCode fires once, as soon as the code and the address exist, and BEFORE any browser opens.

	 The order is the point. The person types the code on the page, so the code has to be on screen
	 before a browser takes focus.
	*/
	DeviceCode(userCode, address string)
	BrowserSignIn(address string)
	// BrowserOpened fires after the attempt, saying whether there is now a browser to look at.
	BrowserOpened(opened bool, way signInWay)
	BrowserFailed()
	// Pending fires on each poll that finds the authorization still outstanding.
	Pending()
	// Authorized fires once the browser has authorised and the sign-in is saved.
	Authorized()
	// Failed fires once with a machine-readable reason and the sentence for a person.
	Failed(reason, message string)
}

// textSignIn writes the flow as prose, for a terminal.
type textSignIn struct{ out io.Writer }

// DeviceCode shows the address and the code together. The same words are true for an address with
// no code and for the complete link: both pages ask the person to type the code.
func (t textSignIn) DeviceCode(userCode, address string) {
	fmt.Fprintf(t.out, "To sign in, open this address in a browser, on this computer or another one:\n\n  %s\n\n", address)
	fmt.Fprintf(t.out, "Then type this code on that page: %s\n", userCode)
	fmt.Fprintf(t.out, "Approve only if you started this sign-in yourself.\n")
}

func (t textSignIn) BrowserSignIn(address string) {
	fmt.Fprintf(t.out, "Opening your browser to sign in. Approve the sign-in on that page.\nIf no browser opens, open this address on this computer:\n\n  %s\n\n", address)
}

func (t textSignIn) BrowserOpened(opened bool, way signInWay) {
	if way == wayLocal {
		if !opened {
			t.BrowserFailed()
		}
		fmt.Fprint(t.out, "Waiting for your approval")
		return
	}
	if opened {
		fmt.Fprintf(t.out, "A browser should open that address now.\n")
	}
	fmt.Fprintf(t.out, "\nWaiting for authorization")
}

func (t textSignIn) BrowserFailed() {
	fmt.Fprintln(t.out, "\nThe browser did not open. Open the address above yourself.")
}

func (t textSignIn) Pending()           { fmt.Fprint(t.out, ".") }
func (t textSignIn) Authorized()        { fmt.Fprintf(t.out, "\n\nExchanging token...") }
func (t textSignIn) Failed(_, _ string) { fmt.Fprintln(t.out) }

/*
jsonSignIn writes one JSON object per line, flushed as it happens.

NDJSON rather than one document at the end, because the point is a status that CHANGES while the
person is looking at it. A single document could only be written once the flow had finished, by
which time nobody needs it.
*/
type jsonSignIn struct {
	out io.Writer
	mu  sync.Mutex
}

type signInEvent struct {
	Event    string `json:"event"`
	DeviceID string `json:"deviceId,omitempty"`
	URL      string `json:"url,omitempty"`
	// BrowserOpened says whether the CLI managed to open a browser. False is not a failure: it is
	// the case the URL exists for, and the caller should show it prominently rather than as a
	// footnote.
	BrowserOpened *bool  `json:"browserOpened,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Message       string `json:"message,omitempty"`
}

func (j *jsonSignIn) emit(event signInEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	encoded, err := json.Marshal(event)
	if err != nil {
		return
	}
	fmt.Fprintf(j.out, "%s\n", encoded)
	if flusher, ok := j.out.(interface{ Flush() error }); ok {
		_ = flusher.Flush()
	}
}

// DeviceCode keeps the key names that RunOS Desktop reads: deviceId is the code that the person
// types.
func (j *jsonSignIn) DeviceCode(userCode, address string) {
	j.emit(signInEvent{Event: "device_code", DeviceID: userCode, URL: address})
}

func (j *jsonSignIn) BrowserSignIn(address string) {
	j.emit(signInEvent{Event: "browser_sign_in", URL: address})
}

func (j *jsonSignIn) BrowserOpened(opened bool, _ signInWay) {
	value := opened
	j.emit(signInEvent{Event: "browser_opened", BrowserOpened: &value})
}

func (j *jsonSignIn) BrowserFailed() { j.BrowserOpened(false, wayCode) }

func (j *jsonSignIn) Pending()    { j.emit(signInEvent{Event: "pending"}) }
func (j *jsonSignIn) Authorized() { j.emit(signInEvent{Event: "authorized"}) }

// Notice reports something the person should know that does not stop the sign-in. A caller that
// does not know the event ignores it (RunOS Desktop does, by design: SignInEvent.parse).
func (j *jsonSignIn) Notice(reason, message string) {
	j.emit(signInEvent{Event: "notice", Reason: reason, Message: message})
}

func (j *jsonSignIn) Failed(reason, message string) {
	j.emit(signInEvent{Event: "error", Reason: reason, Message: message})
}
