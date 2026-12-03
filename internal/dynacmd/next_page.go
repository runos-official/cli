package dynacmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// cursorInput is the input through which a list command reads its next page.
const cursorInput = "cursor"

// printNextPage writes the command that reads the next page of a list, when the command
// declares a cursor input and the answer holds nextCursor. The command keeps the positional
// arguments and every flag that the caller set. A body file stays a --file flag when a later
// command can read it again. Otherwise the command carries what only the body held.
func printNextPage(w io.Writer, cmd *cobra.Command, args []string, cmdDef manifest.Command, inputs map[string]any, respBody []byte) {
	if _, declared := bodyFileFieldTypes(cmdDef)[cursorInput]; !declared {
		return
	}
	var page struct {
		NextCursor string `json:"nextCursor"`
	}
	if json.Unmarshal(respBody, &page) != nil || page.NextCursor == "" {
		return
	}
	cursor := []string{"--" + cursorInput, output.ShellArgument(page.NextCursor)}
	words := strings.Fields(cmd.CommandPath())
	for _, arg := range args {
		words = append(words, output.ShellArgument(arg))
	}
	file, _ := cmd.Flags().GetString("file")
	carried := file != "" && !canReadAgain(file)
	skipped := []string{cursorInput, "json", "yes"}
	if carried {
		skipped = append(skipped, "file")
	}
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if !slices.Contains(skipped, flag.Name) {
			words = append(words, flagWords(cmd, flag)...)
		}
	})
	pipe := ""
	if only := bodyOnlyInputs(cmd, args, cmdDef, inputs); carried && len(only) > 0 {
		text, err := bodyText(only)
		if err != nil {
			fmt.Fprintf(w, "More pages exist, but the body of this call cannot be written into a command (%v). Run the call again with %s.\n",
				err, strings.Join(cursor, " "))
			return
		}
		pipe = "printf '%s' " + output.ShellArgument(text) + " | "
		words = append(words, "--file", "-")
	}
	fmt.Fprintf(w, "Next page: %s%s\n", pipe, strings.Join(append(words, cursor...), " "))
}

// canReadAgain reports whether a later command can read the same body from path. Standard
// input, a pipe and a descriptor path give their content once, or only to this process.
func canReadAgain(path string) bool {
	if isStdinPath(path) || strings.HasPrefix(path, "/dev/") || strings.HasPrefix(path, "/proc/") {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// flagWords writes one set flag as a shell command takes it.
func flagWords(cmd *cobra.Command, flag *pflag.Flag) []string {
	name := "--" + flag.Name
	switch flag.Value.Type() {
	case "bool":
		return []string{name + "=" + flag.Value.String()}
	case "stringArray":
		values, _ := cmd.Flags().GetStringArray(flag.Name)
		var words []string
		for _, value := range values {
			words = append(words, name, output.ShellArgument(value))
		}
		return words
	}
	return []string{name, output.ShellArgument(flag.Value.String())}
}

// bodyOnlyInputs returns the inputs of a call that only its body holds: each one that no
// argument and no set flag gives, and that differs from the manifest default. A positional
// field is one of them when the call has no argument for its slot, because the body can give
// it too.
func bodyOnlyInputs(cmd *cobra.Command, args []string, cmdDef manifest.Command, inputs map[string]any) map[string]any {
	given := map[string]bool{cursorInput: true}
	defaults := map[string]any{}
	if cmdDef.Input != nil {
		slot := 0
		for _, field := range cmdDef.Input.Fields {
			if field.Default != nil {
				defaults[field.Name] = field.Default
			}
			if field.Positional {
				given[field.Name] = slot < len(args)
				slot++
			}
		}
		for _, flag := range cmdDef.Input.Flags {
			defaults[flag.Name] = flag.Default
		}
	}
	only := map[string]any{}
	for name, value := range inputs {
		preset, hasDefault := defaults[name]
		if given[name] || cmd.Flags().Changed(flagNameFor(name)) || (hasDefault && reflect.DeepEqual(value, preset)) {
			continue
		}
		only[name] = value
	}
	return only
}

// bodyText writes inputs as one line of JSON, which a body file accepts. The body form keeps
// every kind of input, also those that have no flag form.
func bodyText(inputs map[string]any) (string, error) {
	var text strings.Builder
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(inputs); err != nil {
		return "", err
	}
	return strings.TrimSuffix(text.String(), "\n"), nil
}
