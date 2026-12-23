package dynacmd

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/runos-official/cli/internal/manifest"
	"gopkg.in/yaml.v3"
)

// stdinYAMLBodyCap caps the bytes we'll slurp from stdin so a runaway
// pipe can't consume unbounded memory. 10 MiB is well above any
// reasonable manifest-driven body payload.
const stdinYAMLBodyCap = 10 << 20

// Cache stdin reads so the multiple call sites (PreRunE required-field
// gate via bodyFileProvidesField / bodyFilePresentsField, and the
// collectInput body merge) all see the same content. Without this, the
// first reader consumes os.Stdin and subsequent readers see an empty
// body. Regression target: I15-B.
var (
	stdinYAMLOnce sync.Once
	stdinYAMLData map[string]any
	stdinYAMLRaw  []byte
	stdinYAMLErr  error
)

// bodyFiles holds the first read of each body file path, result or error, for the life of the
// process (one command). Two reasons. A pipe path (`-f <(cat body.yaml)`) yields its content once, and a
// second read returned an empty body: a delete then went to the default cluster without the
// options of the file. And the destructive confirmation shows what the file held, so the
// request must carry that content even if the file changes while the operator reads.
var bodyFiles sync.Map // path -> bodyFileRead

// bodyFileRead is the outcome of the one read of a body file. raw keeps the bytes, so the
// spelling of a value stays readable (bodyFileScalarText).
type bodyFileRead struct {
	data map[string]any
	raw  []byte
	err  error
}

// isStdinPath reports whether path is one of the conventional aliases
// for "read from stdin": the kubectl-style `-` sentinel, or the
// platform-specific filesystem links `/dev/stdin` / `/dev/fd/0` /
// `/proc/self/fd/0`. I27-S/X root cause: pre-fix the cache was keyed
// on `-` only, so a caller passing `-f /dev/stdin` (the obvious
// kubectl-equivalent literal path) bypassed it. The missing-required
// gate calls bodyFileProvidesField (loadYAMLFile internally) BEFORE
// collectInput does, and the first read drained the herestring/pipe,
// so collectInput's read got an empty file and the wire body sent
// `null`. Conductor (correctly) returned a structured 400 on a real
// empty body, but on a `null` body fell through to its internal-error
// path and returned a bare 500. Aliasing every stdin shape to the
// cached `-` branch closes the gap for every reasonable CI invocation.
func isStdinPath(path string) bool {
	switch path {
	case "-", "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0":
		return true
	}
	return false
}

// loadYAMLFile parses the YAML body at path. The conventional `-`
// path (and its filesystem aliases /dev/stdin, /dev/fd/0,
// /proc/self/fd/0) reads from stdin (kubectl-style), enabling
// `runos <cmd> -f - <<EOF` (or `-f /dev/stdin <<<`) pipes in CI
// without an intermediate temp file. Every path is read once:
// later calls return the first content (I27-S/X, bodyFiles).
// A caller must not change the returned map.
func loadYAMLFile(path string) (map[string]any, error) {
	if isStdinPath(path) {
		stdinYAMLOnce.Do(func() {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, stdinYAMLBodyCap+1))
			if err != nil {
				stdinYAMLErr = fmt.Errorf("read stdin: %w", err)
				return
			}
			if len(data) > stdinYAMLBodyCap {
				stdinYAMLErr = fmt.Errorf("stdin body exceeds %d-byte cap", stdinYAMLBodyCap)
				return
			}
			stdinYAMLRaw = data
			if err := yaml.Unmarshal(data, &stdinYAMLData); err != nil {
				stdinYAMLErr = fmt.Errorf("parse stdin as YAML: %w", err)
				return
			}
		})
		return stdinYAMLData, stdinYAMLErr
	}
	if cached, ok := bodyFiles.Load(path); ok {
		read := cached.(bodyFileRead)
		return read.data, read.err
	}
	read := readYAMLFile(path)
	bodyFiles.Store(path, read)
	return read.data, read.err
}

// emptyMeansNoPin reports whether key, with no value in the body file, is
// left out of the request: the optional node affinity of a service that is
// created. The API refuses a null there, and services sync leaves it out too
// (FCR 549). An empty list keeps its own meaning.
func emptyMeansNoPin(cmdDef manifest.Command, key string) bool {
	if key != "nodeAffinityTags" || !strings.HasPrefix(cmdDef.Command, "services/") || !strings.HasSuffix(cmdDef.Command, "/add") {
		return false
	}
	return slices.ContainsFunc(cmdDef.Input.Fields, func(f manifest.Field) bool {
		return f.Name == key && f.Type == "array" && !f.Required && !f.Positional
	})
}

func readYAMLFile(path string) bodyFileRead {
	raw, err := os.ReadFile(path)
	if err != nil {
		return bodyFileRead{err: err}
	}

	var result map[string]any
	if err := yaml.Unmarshal(raw, &result); err != nil {
		return bodyFileRead{raw: raw, err: err}
	}

	return bodyFileRead{data: result, raw: raw}
}

// bodyFileScalarText returns a top level scalar as the body file spells it, from the one
// read of a file that loadYAMLFile loaded. The decoded value cannot show the spelling:
// YAML reads an unquoted 00123 as the number 83.
func bodyFileScalarText(path, key string) (string, bool) {
	raw := stdinYAMLRaw
	if !isStdinPath(path) {
		cached, ok := bodyFiles.Load(path)
		if !ok {
			return "", false
		}
		raw = cached.(bodyFileRead).raw
	}
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", false
	}
	pairs := doc.Content[0].Content
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i].Value != key {
			continue
		}
		value := pairs[i+1]
		if value.Kind == yaml.AliasNode {
			value = value.Alias
		}
		return value.Value, value.Kind == yaml.ScalarNode
	}
	return "", false
}
