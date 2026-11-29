package mcp

import "os"

// runosExecutable finds the runos binary that the subprocess tools
// (deploy, jobs_follow, run, the static apps and services tools) re-exec.
// In production it is the binary that runs this MCP server. Tests point it
// at a freshly built runos binary, because under `go test` the running
// binary is the test binary.
var runosExecutable = os.Executable
