package dynacmd

import (
	"encoding/json"
	"fmt"
	"io"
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
// arguments and every flag that the caller set.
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
	words := strings.Fields(cmd.CommandPath())
	for _, arg := range args {
		words = append(words, output.ShellArgument(arg))
	}
	// A body read from standard input cannot be read a second time, so its values are
	// written as flags.
	file, _ := cmd.Flags().GetString("file")
	fromStdin := isStdinPath(file)
	skipped := []string{cursorInput, "json", "yes"}
	if fromStdin {
		skipped = append(skipped, "file")
		words = append(words, bodyFlags(cmd, cmdDef, inputs)...)
	}
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if !slices.Contains(skipped, flag.Name) {
			words = append(words, flagWords(cmd, flag)...)
		}
	})
	words = append(words, "--"+cursorInput, output.ShellArgument(page.NextCursor))
	fmt.Fprintf(w, "Next page: %s\n", strings.Join(words, " "))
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

// bodyFlags writes the inputs that came from a body file and that no flag or argument holds.
func bodyFlags(cmd *cobra.Command, cmdDef manifest.Command, inputs map[string]any) []string {
	var words []string
	for _, field := range cmdDef.Input.Fields {
		value, ok := inputs[field.Name]
		flag := flagNameFor(field.Name)
		if !ok || field.Positional || field.Name == cursorInput || cmd.Flags().Changed(flag) || reflect.DeepEqual(value, field.Default) {
			continue
		}
		// A list goes back as one flag for each element.
		elements, list := value.([]any)
		if !list {
			elements = []any{value}
		}
		for _, element := range elements {
			words = append(words, "--"+flag+"="+output.ShellArgument(QueryParamValue(element)))
		}
	}
	return words
}
