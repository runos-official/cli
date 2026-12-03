package output

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
)

// backupListShape is one of the two backup list answers: the files of an object storage
// integration, or the owners of those files.
type backupListShape struct {
	field string
	noun  string
	isRow func(row map[string]any) bool
}

var backupListShapes = []backupListShape{
	// A file of an unknown shape carries no owner, so a file row is known by its key.
	{field: "files", noun: "backup files", isRow: func(row map[string]any) bool {
		_, deletable := row["deletable"].(bool)
		return deletable && stringValue(row["key"]) != ""
	}},
	{field: "owners", noun: "backup owners", isRow: func(row map[string]any) bool {
		_, deletable := row["deletable"].(bool)
		return deletable && stringValue(row["ownerKind"]) != "" && stringValue(row["ownerId"]) != ""
	}},
}

// formatBackupList renders a backup list answer in blocks, because a key that the generic
// table cuts cannot be passed to a delete. Every other response reports false.
func (f *Formatter) formatBackupList(data []byte, definition *manifest.Output) (bool, error) {
	envelope, ok := decodeJSONObject(data)
	if !ok {
		return false, nil
	}
	for _, shape := range backupListShapes {
		rows, ok := backupRows(envelope, definition, shape)
		if ok {
			renderBackupList(os.Stdout, shape, envelope, rows)
			return true, nil
		}
	}
	return false, nil
}

// backupRows returns the rows of envelope when it is a list of the given shape. An empty page
// has no row to know it by, so it must also carry or declare the notices of a backup list.
func backupRows(envelope map[string]any, definition *manifest.Output, shape backupListShape) ([]map[string]any, bool) {
	raw, ok := envelope[shape.field].([]any)
	if !ok {
		return nil, false
	}
	if len(raw) == 0 {
		_, notices := envelope["notices"].([]any)
		declared := definition != nil && slices.Contains(definition.FieldNames(), shape.field) &&
			slices.Contains(definition.FieldNames(), "notices")
		return nil, notices || declared
	}
	rows, ok := arrayOfObjects(raw)
	if !ok || slices.ContainsFunc(rows, func(row map[string]any) bool { return !shape.isRow(row) }) {
		return nil, false
	}
	return rows, true
}

func renderBackupList(w io.Writer, shape backupListShape, envelope map[string]any, rows []map[string]any) {
	for _, row := range rows {
		if shape.field == "files" {
			writeBackupFileRow(w, row)
		} else {
			writeBackupOwnerRow(w, row)
		}
		fmt.Fprintln(w)
	}
	cursor := stringValue(envelope["nextCursor"])
	switch {
	case len(rows) == 0 && cursor != "":
		fmt.Fprintf(w, "This page holds no %s. More pages exist.\n", shape.noun)
	case len(rows) == 0:
		fmt.Fprintf(w, "No %s exist for this list.\n", shape.noun)
	case cursor != "":
		fmt.Fprintln(w, "More pages exist.")
	}
	if notices, ok := envelope["notices"].([]any); ok {
		for _, notice := range notices {
			fmt.Fprintf(w, "Notice: %s\n", Printable(formatValue(notice)))
		}
	}
	writeAdditiveFields(w, envelope, "", shape.field, "nextCursor", "notices")
}

func writeBackupFileRow(w io.Writer, row map[string]any) {
	// The key stands alone on its line, so a copy takes the key and nothing else.
	fmt.Fprintln(w, Printable(stringValue(row["key"])))
	if kind := stringValue(row["ownerKind"]); kind != "" {
		owner := Printable(kind + " " + stringValue(row["ownerId"]))
		if name := stringValue(row["ownerName"]); name != "" {
			owner += " (" + Printable(name) + ")"
		}
		writeBackupField(w, "owner", owner)
	}
	writeBackupField(w, "owner state", Printable(stringValue(row["ownerState"])))
	writeBackupField(w, "kind", Printable(stringValue(row["kind"])))
	writeBackupField(w, "time", Printable(stringValue(row["time"])))
	if size, ok := row["sizeBytes"]; ok {
		writeBackupField(w, "size", readableSize(size))
	}
	writeBackupRowEnd(w, row, "key", "ownerKind", "ownerId", "ownerName", "ownerState", "kind", "time", "sizeBytes")
}

func writeBackupOwnerRow(w io.Writer, row map[string]any) {
	fmt.Fprintln(w, Printable(stringValue(row["ownerKind"])+" "+stringValue(row["ownerId"])))
	writeBackupField(w, "name", Printable(stringValue(row["ownerName"])))
	writeBackupField(w, "owner state", Printable(stringValue(row["ownerState"])))
	writeBackupField(w, "kind", Printable(stringValue(row["kind"])))
	writeBackupRowEnd(w, row, "ownerKind", "ownerId", "ownerName", "ownerState", "kind")
}

// writeBackupRowEnd writes the verdict of a row, then every field that the contract does not
// name, so that a later field of Conductor is not lost.
func writeBackupRowEnd(w io.Writer, row map[string]any, written ...string) {
	if deletable, ok := row["deletable"].(bool); ok {
		writeBackupField(w, "deletable", yesNo(deletable))
	}
	writeBackupField(w, "reason", reasonText(stringValue(row["reason"]), stringValue(row["reasonCode"])))
	writeAdditiveFields(w, row, "  ", append(written, "deletable", "reason", "reasonCode")...)
}

func writeAdditiveFields(w io.Writer, object map[string]any, indent string, written ...string) {
	for _, name := range slices.Sorted(maps.Keys(object)) {
		if !slices.Contains(written, name) {
			fmt.Fprintf(w, "%s%s: %s\n", indent, Printable(name), Printable(formatValue(object[name])))
		}
	}
}

// readableSize renders a byte count in a binary unit, with the exact count beside it.
func readableSize(value any) string {
	number, ok := value.(json.Number)
	if !ok {
		return Printable(formatValue(value))
	}
	bytes, err := number.Int64()
	if err != nil || bytes < 1024 {
		return number.String() + " bytes"
	}
	units := strings.Fields("KiB MiB GiB TiB PiB EiB")
	size, unit := float64(bytes)/1024, 0
	for size >= 1024 && unit < len(units)-1 {
		size, unit = size/1024, unit+1
	}
	return fmt.Sprintf("%.1f %s (%d bytes)", size, units[unit], bytes)
}
