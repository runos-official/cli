package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

// runDeployTool runs the deploy tool's argv (buildDeployArgs) with the
// runos binary at execPath and shapes the result. A dry run that exits
// 2 is the server's refuse decision, not a failure: its output (the
// decision and the change list) is the tool's answer, as for apps_diff.
// For a dry run that answers JSON, result is that JSON alone and notes
// holds what the CLI said beside it (FCR 2925). Otherwise notes is empty.
func runDeployTool(execPath string, args map[string]any) (result, notes string, err error) {
	cmdArgs := buildDeployArgs(args)

	// Execute the deploy command with a 10-minute timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, execPath, cmdArgs...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()

	// Combine output
	output := stdout.String()
	if stderr.Len() > 0 {
		if output != "" {
			output += "\n"
		}
		output += stderr.String()
	}

	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		refusedDryRun := ok && exitErr.ExitCode() == 2 && boolArg(args, "dry_run")
		if !refusedDryRun && output == "" {
			return "", "", fmt.Errorf("deploy failed: %w", err)
		}
		if !refusedDryRun {
			return "", "", fmt.Errorf("deploy failed: %s", output)
		}
	}
	if boolArg(args, "dry_run") && json.Valid(stdout.Bytes()) {
		return stdout.String(), stderr.String(), nil
	}
	return output, "", nil
}

// textBlocks returns one text block for each text that is not empty.
func textBlocks(texts ...string) []ContentBlock {
	var blocks []ContentBlock
	for _, text := range texts {
		if text != "" {
			blocks = append(blocks, ContentBlock{Type: "text", Text: text})
		}
	}
	return blocks
}
