package dynacmd

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/testterminal"
	"github.com/spf13/cobra"
)

// answerYesAtTerminal runs leaf with a terminal on stdin. When the question is on screen it
// runs meanwhile, as a second shell would, and only then answers y.
func answerYesAtTerminal(t *testing.T, leaf *cobra.Command, meanwhile func()) (stderr string, runErr error) {
	t.Helper()
	master, slave := testterminal.Open(t)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer reader.Close()
	sink, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open the null device: %v", err)
	}
	defer sink.Close()
	previousIn, previousOut, previousErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = slave, sink, writer
	defer func() { os.Stdin, os.Stdout, os.Stderr = previousIn, previousOut, previousErr }()

	var seen strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		chunk := make([]byte, 256)
		asked := false
		for {
			n, readErr := reader.Read(chunk)
			seen.Write(chunk[:n])
			if !asked && strings.Contains(seen.String(), "Proceed? [y/N] ") {
				asked = true
				meanwhile()
				if _, err := master.WriteString("y\n"); err != nil {
					t.Errorf("answer: %v", err)
				}
			}
			if readErr != nil {
				return
			}
		}
	}()
	runErr = leaf.Execute()
	_ = writer.Close()
	<-done
	return seen.String(), runErr
}

// loginDelete names no account and no cluster in its path (FCR 3312).
var loginDelete = manifest.Command{Command: "user/account/delete", Endpoint: "/user/account", Method: http.MethodDelete}

// Review finding 2354: the confirmation and the executor read the saved config separately,
// and the question has no time limit. `runos config set cid` in a second shell moved a
// confirmed delete to another cluster.
func TestConfirmedDestinationCannotMove(t *testing.T) {
	const moved = "changed while the question was open"
	account := "/" + warnTestAccountID
	cases := []struct {
		name string
		cmd  manifest.Command
		argv []string
		file string
		env  string
		// accountEnv is RUNOS_ACCOUNT_ID, which wins over the saved account.
		accountEnv string
		// after is the saved config another shell writes while the question is open.
		after *config.Config
		// rewrite replaces the -f file while the question is open.
		rewrite  string
		wantCall string
		wantErr  []string
	}{
		{name: "the default cluster is swapped", cmd: clustersDelete, argv: []string{"--delete-backups"}, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: "swapped"}, wantErr: []string{moved, warnTestClusterID, "swapped"}},
		{name: "the default cluster is removed", cmd: clustersDelete, after: &config.Config{AccountID: warnTestAccountID}, wantErr: []string{moved, warnTestClusterID}},
		{name: "the default cluster of a service delete is swapped", cmd: postgresqlDelete, argv: []string{"svc1"}, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: "swapped"}, wantErr: []string{moved, "swapped"}},
		{name: "the account is switched under a named cluster", cmd: clustersDelete, argv: []string{"abc"}, after: &config.Config{AccountID: "acct2", DefaultClusterID: warnTestClusterID}, wantErr: []string{moved, warnTestAccountID, "acct2"}},
		{name: "the account is switched under a backup delete", cmd: backupFilesDelete, argv: []string{"intg1", "--key", "k"}, after: &config.Config{AccountID: "acct2", DefaultClusterID: warnTestClusterID}, wantErr: []string{moved, "acct2"}},
		{name: "another person signs in to the same account", cmd: clustersDelete, argv: []string{"--delete-backups"}, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: warnTestClusterID, APIKey: "other-key"}, wantErr: []string{moved, "another person", "Nothing was sent"}},
		{name: "another person signs in before a login is deleted", cmd: loginDelete, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: warnTestClusterID, APIKey: "other-key"}, wantErr: []string{moved, "another person", "Nothing was sent"}},
		{name: "a login is deleted by the person who confirmed", cmd: loginDelete, after: &config.Config{AccountID: "acct2"}, wantCall: "DELETE /user/account "},
		{name: "nothing changes", cmd: clustersDelete, argv: []string{"--delete-backups"}, wantCall: "DELETE " + account + "/clusters/" + warnTestClusterID + "?deleteBackups=true "},
		{name: "a named cluster does not follow the default", cmd: clustersDelete, argv: []string{"abc"}, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: "swapped"}, wantCall: "DELETE " + account + "/clusters/abc?deleteBackups=false "},
		{name: "the environment default does not follow the saved default", cmd: clustersDelete, env: "fromenv", after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: "swapped"}, wantCall: "DELETE " + account + "/clusters/fromenv?deleteBackups=false "},
		{name: "an account scoped delete ignores the default cluster", cmd: backupFilesDelete, argv: []string{"intg1", "--key", "k"}, after: &config.Config{AccountID: warnTestAccountID, DefaultClusterID: "swapped"}, wantCall: "POST " + account + `/integrations/intg1/backup-files/delete {"key":"k"}`},
		{name: "the environment account does not follow the saved account", cmd: clustersDelete, argv: []string{"abc"}, accountEnv: "envacct", after: &config.Config{AccountID: "acct2"}, wantCall: "DELETE /envacct/clusters/abc?deleteBackups=false "},
		{name: "a rewritten body file changes nothing", cmd: clustersDelete, file: "cid: shown\n", rewrite: "cid: swapped\n", wantCall: "DELETE " + account + "/clusters/shown?deleteBackups=false "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, calls := wireRecorder(t)
			warnEnv(t, url)
			t.Setenv("RUNOS_CLUSTER_ID", tc.env)
			t.Setenv("RUNOS_ACCOUNT_ID", tc.accountEnv)
			argv := append([]string{}, tc.argv...)
			path := ""
			if tc.file != "" {
				path = bodyFile(t, tc.file)
				argv = append(argv, "-f", path)
			}
			leaf := leafFor(tc.cmd, url)
			leaf.SetArgs(argv)
			stderr, err := answerYesAtTerminal(t, leaf, func() {
				if tc.after != nil {
					changed := *tc.after
					changed.ConductorURL = url
					if changed.APIKey == "" {
						changed.APIKey = warnTestPAT
					}
					if err := changed.Save(); err != nil {
						t.Errorf("save the changed config: %v", err)
					}
				}
				if tc.rewrite != "" {
					if err := os.WriteFile(path, []byte(tc.rewrite), 0o600); err != nil {
						t.Errorf("rewrite the body file: %v", err)
					}
				}
			})
			if !strings.Contains(stderr, "Proceed? [y/N] ") {
				t.Fatalf("no question was asked: stderr=%q err=%v", stderr, err)
			}
			got := calls()
			if tc.wantCall != "" {
				if err != nil || len(got) != 1 || got[0] != tc.wantCall {
					t.Errorf("err = %v, requests = %q, want [%q]", err, got, tc.wantCall)
				}
				return
			}
			if len(got) != 0 {
				t.Errorf("requests = %q, want none", got)
			}
			if err == nil {
				t.Fatal("the moved delete was not refused")
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q misses %q", err, want)
				}
			}
		})
	}
}
