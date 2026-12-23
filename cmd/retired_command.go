package cmd

import (
	"fmt"
	"os"
	"strings"
)

// retiredCommands maps a command path that RunOS removed to the command that replaces it.
// The server drops a removed command from the manifest, so without this table cobra answers
// only "unknown command" (FCR 3828). Add a row when a published command goes away.
var retiredCommands = map[string]string{
	"clusters/kubeconfig": "runos kube access",
}

// retiredCommandNotice returns the sentence for a typed path that is, or starts with, a
// retired command, and "" for any other path. Tokens after the command are its old arguments.
func retiredCommandNotice(typedPath string) string {
	for path, replacement := range retiredCommands {
		if typedPath == path || strings.HasPrefix(typedPath, path+"/") {
			return fmt.Sprintf("`runos %s` was removed. Use `%s` instead.", strings.ReplaceAll(path, "/", " "), replacement)
		}
	}
	return ""
}

// explainRetiredCommand prints the notice on stderr and reports whether it printed one.
func explainRetiredCommand(typedPath string) bool {
	notice := retiredCommandNotice(typedPath)
	if notice == "" {
		return false
	}
	fmt.Fprintf(os.Stderr, "\n%s\n", notice)
	return true
}
