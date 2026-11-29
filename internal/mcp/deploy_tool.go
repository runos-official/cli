package mcp

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"
)

// runDeployTool runs the deploy tool's argv (buildDeployArgs) with the
// runos binary at execPath and shapes the result. A dry run that exits
// 2 is the server's refuse decision, not a failure: its output (the
// decision and the change list) is the tool's answer, as for apps_diff.
func runDeployTool(execPath string, args map[string]any) (string, error) {
	cmdArgs := buildDeployArgs(args)

	// Execute the deploy command with a 10-minute timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, execPath, cmdArgs...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	// Combine output
	output := stdout.String()
	if stderr.Len() > 0 {
		if output != "" {
			output += "\n"
		}
		output += stderr.String()
	}

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 && boolArg(args, "dry_run") {
			return output, nil
		}
		if output == "" {
			return "", fmt.Errorf("deploy failed: %w", err)
		}
		return "", fmt.Errorf("deploy failed: %s", output)
	}

	return output, nil
}
