package cmd

import (
	"os"
	"strings"
	"testing"
)

// answerInTerminal makes the prompts of the test read answer, as if a person
// typed it in a terminal.
func answerInTerminal(t *testing.T, answer string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(answer + "\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	stdin, isTerminal := os.Stdin, stdinIsTerminal
	os.Stdin, stdinIsTerminal = r, func() bool { return true }
	t.Cleanup(func() { os.Stdin, stdinIsTerminal = stdin, isTerminal; r.Close() })
}

// answerYesTwiceInTerminal answers the question about a removal and the one about the deploy. The
// CLI reads up to 4096 bytes for a question, so the first answer fills them.
func answerYesTwiceInTerminal(t *testing.T) {
	t.Helper()
	answerInTerminal(t, "y"+strings.Repeat(" ", 4094)+"\ny")
}

// FCR 4065: after the answer "n" the command ended with exit code 1 and
// printed nothing. cobra prints a returned error unless the command
// silences it.
func TestADeployThatAPersonStopsSaysSo(t *testing.T) {
	for _, tc := range []struct{ name, yaml, prompt, want string }{
		{"at the domain question", domainDriftHead + emptyAt3000, "Proceed with removal?", "deploy cancelled to keep the custom domain(s); nothing changed"},
		{"at the deploy question", domainDriftHead + silentPorts, "Proceed with deploy?", "deploy cancelled; nothing changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := domainDriftWorld(t, keepsOnUpload())
			answerInTerminal(t, "n")
			run := runDeployInWorld(t, w, tc.yaml, nil)
			if !strings.Contains(run.stderr, tc.prompt) {
				t.Fatalf("the CLI did not ask %q\n%s", tc.prompt, run.stderr)
			}
			if run.err == nil || run.err.Error() != tc.want || run.silenced {
				t.Errorf("err = %v, silenced = %v; want %q, printed", run.err, run.silenced, tc.want)
			}
			if w.count(routePrepare) != 0 || run.tarballs != 0 {
				t.Errorf("%d deploy requests and %d archives after the answer n", w.count(routePrepare), run.tarballs)
			}
			for name, sum := range run.before {
				if run.after[name] != sum {
					t.Errorf("%s changed after the answer n", name)
				}
			}
		})
	}

	t.Run("under --json", func(t *testing.T) {
		w := domainDriftWorld(t, keepsOnUpload())
		answerInTerminal(t, "n")
		run := runDeployInWorld(t, w, domainDriftHead+silentPorts, map[string]string{"json": "true"})
		if got := decodeJSONObject(t, run.stdout)["error"]; got != "deploy cancelled; nothing changed" || !run.silenced {
			t.Errorf("error = %v, silenced = %v; want the reason in the one JSON document", got, run.silenced)
		}
	})
}
