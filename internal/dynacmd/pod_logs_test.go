package dynacmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/manifest"
)

var podLogsCmd = manifest.Command{
	Command:  "apps/logs",
	Endpoint: "/:aid/:cid/apps/:id/logs",
	Method:   http.MethodGet,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "id", Type: "string", Positional: true, Required: true},
	}},
	Output: &manifest.Output{Type: "array", Fields: []manifest.OutputField{
		{Name: "timestamp"}, {Name: "podName"}, {Name: "containerName"}, {Name: "message"},
	}},
}

const noPodText = "No pod was found."

// logAnswer is one answer of a pod-logs reader, in the envelope that the server sends.
func logAnswer(entries ...string) string {
	return `{"entries":[` + strings.Join(entries, ",") + `]}`
}

func logEntry(second int, pod, container, message string) string {
	entry, _ := json.Marshal(map[string]string{
		"timestamp": fmt.Sprintf("2026-01-02T03:04:%02dZ", second),
		"podName":   pod, "containerName": container, "message": message,
	})
	return string(entry)
}

func logNotice(second int, pod, message string) string {
	return logEntry(second, pod, "<diagnostic>", message)
}

// runPodLogs runs the logs command against a server that gives the answers in order. With
// follow, the last answer comes with an interrupt, which is how a person ends the command.
func runPodLogs(t *testing.T, jsonOutput, follow bool, answers ...string) {
	t.Helper()
	previous := podLogPollInterval
	podLogPollInterval = 20 * time.Millisecond
	t.Cleanup(func() { podLogPollInterval = previous })

	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(asked.Add(1))
		if follow && n == len(answers) {
			self, err := os.FindProcess(os.Getpid())
			if err == nil {
				err = self.Signal(os.Interrupt)
			}
			if err != nil {
				t.Errorf("interrupt: %v", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answers[min(n, len(answers))-1])
	}))
	t.Cleanup(srv.Close)
	warnEnv(t, srv.URL)
	cmd := warnCmd(t, podLogsCmd, jsonOutput, follow)
	if err := NewExecutor(srv.URL).Execute(cmd, []string{"app1"}, podLogsCmd); err != nil {
		t.Errorf("logs: %v", err)
	}
	if got := int(asked.Load()); got < len(answers) {
		t.Errorf("the command asked %d times, want %d", got, len(answers))
	}
}

func TestPodLogsShowANoticeAsANotice(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		read := captureSplit(t)
		runPodLogs(t, false, false, logAnswer(logNotice(1, "app1", noPodText)))
		stdout, stderr := read()
		if stdout != "" || stderr != noPodText+"\n" {
			t.Errorf("stdout %q, stderr %q", stdout, stderr)
		}
	})
	t.Run("json", func(t *testing.T) {
		read := captureSplit(t)
		runPodLogs(t, true, false, logAnswer(logNotice(1, "app1", noPodText)))
		stdout, _ := read()
		want := []any{map[string]any{"diagnostic": noPodText, "entries": []any{}, "logs": []any{}}}
		if got := jsonDocuments(t, stdout); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestPodLogsFollowPrintsANoticeOnceUntilSomethingElse(t *testing.T) {
	answers := []string{
		logAnswer(logNotice(1, "app1", noPodText)),
		logAnswer(logNotice(2, "app1", noPodText)),
		logAnswer(logNotice(3, "app1", noPodText)),
		logAnswer(logEntry(4, "web-1", "main", "started")),
		logAnswer(logNotice(5, "app1", noPodText)),
		logAnswer(logNotice(6, "app1", "The pod waits for its image.")),
		logAnswer(logNotice(7, "app1", "The pod waits for its image.")),
	}
	t.Run("text", func(t *testing.T) {
		read := captureCombined(t)
		runPodLogs(t, false, true, answers...)
		want := noPodText + "\n2026-01-02T03:04:04Z [web-1] started\n" + noPodText + "\nThe pod waits for its image.\n"
		if got := read(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("json", func(t *testing.T) {
		read := captureSplit(t)
		runPodLogs(t, true, true, answers...)
		stdout, _ := read()
		notice := func(text string) any { return map[string]any{"diagnostic": text, "entries": []any{}, "logs": []any{}} }
		want := []any{
			notice(noPodText),
			[]any{map[string]any{"timestamp": "2026-01-02T03:04:04Z", "podName": "web-1", "containerName": "main", "message": "started"}},
			notice(noPodText),
			notice("The pod waits for its image."),
		}
		if got := jsonDocuments(t, stdout); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestPodLogsFollowKeepsANoticeBesideLinesToOnce(t *testing.T) {
	const gone = "The node of this pod does not answer."
	read := captureCombined(t)
	runPodLogs(t, false, true,
		logAnswer(logNotice(1, "web-1", gone), logEntry(1, "web-2", "main", "one")),
		logAnswer(logNotice(2, "web-1", gone), logEntry(2, "web-2", "main", "two")),
		logAnswer(logNotice(3, "web-1", gone), logEntry(3, "web-2", "main", "three")),
	)
	want := "2026-01-02T03:04:01Z [web-1] " + gone + "\n" +
		"2026-01-02T03:04:01Z [web-2] one\n" +
		"2026-01-02T03:04:02Z [web-2] two\n" +
		"2026-01-02T03:04:03Z [web-2] three\n"
	if got := read(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func jsonDocuments(t *testing.T, stream string) []any {
	t.Helper()
	var documents []any
	decoder := json.NewDecoder(strings.NewReader(stream))
	for {
		var document any
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			return documents
		}
		if err != nil {
			t.Fatalf("decode %q: %v", stream, err)
		}
		documents = append(documents, document)
	}
}
