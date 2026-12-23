package cmd

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// FCR 2611: the whole command, under both of its names, with another account active than the one
// asked for. The active account is aaaaa.
func TestGrantWithdrawalActsOnlyOnTheAccountThatIsNamed(t *testing.T) {
	const read, withdraw = "GET /v1/accounts/bbbbb/access/grants/g1", "DELETE /v1/accounts/bbbbb/access/grants/g1"
	for _, name := range []string{"withdraw", "revoke"} {
		for _, tc := range []struct {
			name  string
			flags []string
			calls []string
		}{
			{"no account", nil, nil},
			{"an empty account", []string{"--account", ""}, nil},
			{"a named account", []string{"--account", "bbbbb"}, []string{read, withdraw}},
		} {
			t.Run(name+" with "+tc.name, func(t *testing.T) {
				store := &grantStore{byAccount: map[string]map[string]bool{"aaaaa": {"g1": true}, "bbbbb": {"g1": true}}}
				upstream, err := url.Parse(newGrantServer(t, store).URL)
				if err != nil {
					t.Fatal(err)
				}
				proxy := httputil.NewSingleHostReverseProxy(upstream)
				var ifMatch []string
				signedInRoid(t, []string{"aaaaa", "bbbbb"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodDelete {
						ifMatch = append(ifMatch, r.Header.Get("If-Match"))
					}
					proxy.ServeHTTP(w, r)
				}))
				access := &cobra.Command{Use: "access", SilenceErrors: true, SilenceUsage: true}
				access.PersistentFlags().String("account", "", "")
				command := &cobra.Command{Use: accessGrantsWithdrawCmd.Use, Aliases: accessGrantsWithdrawCmd.Aliases,
					Args: accessGrantsWithdrawCmd.Args, RunE: accessGrantsWithdrawCmd.RunE}
				writeFlags(command, true)
				access.AddCommand(command)
				access.SetArgs(append([]string{name, "g1"}, tc.flags...))

				var runErr error
				captureStdout(t, func() { runErr = access.Execute() })

				if refused := runErr != nil && strings.Contains(runErr.Error(), "explicit --account"); refused != (tc.calls == nil) || (runErr == nil) == refused {
					t.Errorf("err = %v", runErr)
				}
				if !slices.Equal(store.calls, tc.calls) {
					t.Errorf("requests = %v, want %v", store.calls, tc.calls)
				}
				if tc.calls != nil && !slices.Equal(ifMatch, []string{`"v1"`}) {
					t.Errorf("If-Match = %v, want the version that was read", ifMatch)
				}
				if !store.byAccount["aaaaa"]["g1"] || store.byAccount["bbbbb"]["g1"] != (tc.calls == nil) {
					t.Errorf("grants after the command = %v", store.byAccount)
				}
			})
		}
	}
}
