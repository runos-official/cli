package roidauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/localsignin"
)

// echo refuses a request with an answer that repeats secrets in each of its texts.
func echo(status int, secrets ...string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, _ *http.Request) bool {
		all := strings.Join(secrets, " ")
		writeStatusJSON(w, status, map[string]string{"error": "bad_" + all, "error_description": "got " + all, "reason": "r " + all})
		return true
	}
}

func TestNoErrorOrValueOfTheLocalWayHoldsASecret(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	code := localsignin.NewSecret("marker-code-000000000000000000000000000000")
	// Each call repeats only what roid can hold at that point of the sign-in.
	atStart := []string{x.attempt.State.Reveal(), x.attempt.Verifier.Reveal()}
	atChange := append(slices.Clone(atStart), request.deviceCode.Reveal())
	secrets := append(slices.Clone(atChange), code.Reveal())

	var texts []string
	record := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		texts = append(texts, fmt.Sprintf("%s: %v %+v %#v", name, err, err, err))
		var e *Error
		if errors.As(err, &e) {
			encoded, _ := json.Marshal(e)
			texts = append(texts, string(encoded), fmt.Sprintf("%+v", *e))
		}
	}
	for _, status := range []int{400, 403, 500} {
		x.answer(echo(status, atStart...))
		_, err := x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
		record("start", err)
		x.answer(echo(status, secrets...))
		_, err = x.c.RedeemLocal(context.Background(), x.key, request, code)
		record("redeem", err)
		x.answer(echo(status, atChange...))
		_, err = x.c.ChangeToCode(context.Background(), x.key, request)
		record("change", err)
	}
	start := LocalStart{Local: request}
	type wrapped struct {
		request LocalRequest
		Request *LocalRequest
		Start   LocalStart
	}
	for name, value := range map[string]any{
		"LocalRequest": *request, "*LocalRequest": request, "LocalStart": start, "*LocalStart": &start,
		"wrapped": wrapped{*request, request, start},
	} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			texts = append(texts, name+": "+fmt.Sprintf(verb, value))
		}
		texts = append(texts, name+": "+string(encoded))
	}
	for _, text := range texts {
		for _, secret := range secrets {
			if strings.Contains(text, secret) || strings.Contains(text, fmt.Sprintf("%x", secret)) {
				t.Errorf("a secret in: %s", text)
			}
		}
	}
	// The text of roid stays, with each secret taken out of it.
	x.answer(echo(400, secrets...))
	_, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
	if !strings.Contains(err.Error(), "got [hidden] [hidden] [hidden] [hidden]") {
		t.Errorf("the text of roid is lost: %v", err)
	}
}
