package roidauth

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"testing"
)

// The person of a token answer is for display. No shape of it may lose the credential.
func TestTheTokenAnswerIsReadWithEveryShapeOfThePerson(t *testing.T) {
	const tokens = `"access_token":"at_example","refresh_token":"rt_example"`
	for _, test := range []struct {
		name, person string
		want         Person
	}{
		{name: "none"},
		{name: "both", person: `{"name":"Bob Example","email":"bob@example.com"}`, want: Person{Name: "Bob Example", Email: "bob@example.com"}},
		{name: "a name alone", person: `{"name":"Bob Example"}`, want: Person{Name: "Bob Example"}},
		{name: "null", person: `null`},
		{name: "a string", person: `"Bob"`},
		{name: "a list", person: `["Bob"]`},
		{name: "a name that is a number", person: `{"name":7,"email":"bob@example.com"}`, want: Person{Email: "bob@example.com"}},
		{name: "values that are objects", person: `{"name":{},"email":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			answer := "{" + tokens + "}"
			if test.person != "" {
				answer = "{" + tokens + `,"person":` + test.person + "}"
			}
			var got Tokens
			if err := json.Unmarshal([]byte(answer), &got); err != nil {
				t.Fatal(err)
			}
			if got.AccessToken != "at_example" || got.RefreshToken != "rt_example" || got.Person != test.want {
				t.Errorf("tokens %+v, want the person %+v", got, test.want)
			}
		})
	}
}

func TestASignInNamesThePersonAndTheAccounts(t *testing.T) {
	f := newFakeRoid(t)
	s := newTestSession(t, f, newMemStore())
	f.approve()
	answers := map[string]string{
		"/device/token": `{"access_token":"at_example","refresh_token":"rt_example","expires_in":600,` +
			`"person":{"name":"Bob Example","email":"bob@example.com"}}`,
		"/v1/me": `{"person_id":"p_bob","name":"Not This"}`,
		"/user/accounts": `{"accounts":[{"aid":"abc12","name":"Own name","companyName":"Example Company"},` +
			`{"aid":"def34","name":"Second"},{"aid":"ghi56"},"jkl78",{"aid":"mno90","name":7}]}`,
	}
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		answer, ours := answers[r.URL.Path]
		if ours {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(answer))
		}
		return ours
	}

	id, err := s.Login(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if id.Name != "Bob Example" || id.Email != "bob@example.com" {
		t.Errorf("person %q %q", id.Name, id.Email)
	}
	if want := map[string]string{"abc12": "Example Company", "def34": "Second"}; !maps.Equal(id.AccountLabels, want) {
		t.Errorf("account labels %v, want %v", id.AccountLabels, want)
	}
	if len(id.Accounts) != 5 {
		t.Errorf("accounts %v, want all five", id.Accounts)
	}
}
