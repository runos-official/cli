package cmd

import (
	"testing"

	"github.com/spf13/pflag"
)

// FCR 3635: Roid filters its grants on an action and on what they reach, and the command had no flag for either.
func TestGrantListSendsTheActionAndTheReachFilter(t *testing.T) {
	flags := func(args ...string) *pflag.FlagSet {
		f := pflag.NewFlagSet("list", pflag.ContinueOnError)
		grantListFlags(f)
		if err := f.Parse(args); err != nil {
			t.Fatal(err)
		}
		return f
	}

	q, err := grantListQuery(flags("--action", "k8s.*", "--reaches", "cluster/c1", "--limit", "50"), "a1")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := q.Encode(), "action=k8s.%2A&limit=50&reaches=acct%2Fa1%2Fcluster%2Fc1"; got != want {
		t.Errorf("query = %q, want %q", got, want)
	}

	if q, err = grantListQuery(flags(), "a1"); err != nil || len(q) != 0 {
		t.Errorf("without a filter: query %v, error %v, want neither", q, err)
	}
	if _, err = grantListQuery(flags("--reaches", "acct/a2/cluster/c1"), "a1"); err == nil {
		t.Error("a scope of another account was sent")
	}
}
