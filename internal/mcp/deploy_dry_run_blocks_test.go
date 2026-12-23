package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// FCR 2925: the decision, a notice of the CLI and the warning about an outdated binary came in one text
// block, which no JSON reader accepts.
func TestADryRunDecisionHasABlockOfItsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for runos is a shell script")
	}
	const decision, notice = `{"decision":"refuse","changes":[]}`, "Note: a notice of the CLI"
	bin := filepath.Join(t.TempDir(), "runos")
	script := "#!/bin/sh\necho '" + decision + "'\necho '" + notice + "' >&2\nexit 2\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	useRunosBinary(t, bin)
	bootstrapRefusalEnv(t, "http://127.0.0.1:1")

	srv := newBootstrapRefusalServer("sensitive_write", "http://127.0.0.1:1")
	srv.bootstrapped, srv.staleBinaryDetected = true, true
	result := callTool(t, srv, "deploy", map[string]any{"dry_run": true})
	if result.IsError {
		t.Fatalf("the dry run returned an error: %+v", result.Content)
	}
	var decisions int
	for _, block := range result.Content {
		var got struct{ Decision string }
		if json.Unmarshal([]byte(block.Text), &got) == nil && got.Decision == "refuse" {
			decisions++
		}
	}
	if decisions != 1 {
		t.Errorf("%d blocks hold the decision as JSON, want 1: %+v", decisions, result.Content)
	}
	all := allText(result)
	if !strings.HasPrefix(all, "[runos-mcp warning]") || !strings.Contains(all, notice) {
		t.Errorf("the warning is not first, or the notice is lost: %+v", result.Content)
	}
}

// allText joins the text blocks of an answer in their order.
func allText(result CallToolResult) string {
	var texts []string
	for _, block := range result.Content {
		texts = append(texts, block.Text)
	}
	return strings.Join(texts, "\n")
}
