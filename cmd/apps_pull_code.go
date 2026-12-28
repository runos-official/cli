package cmd

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/runos-official/cli/internal/apps"
	"github.com/spf13/cobra"
)

// pulledSourceDirDefault returns the sourceDir default pull stamps when
// neither the local yaml nor the server names one. With --code the source
// lands beside the yaml, so the directory-per-app default ".." would point
// deploy at the wrong tree (FCR 754): the default is then "".
func pulledSourceDirDefault(modeDefault string, codeFlag bool) string {
	if codeFlag {
		return ""
	}
	return modeDefault
}

// localSourceDir reads the sourceDir of the yaml already in appDir, for the
// code-only pull that does not load server state. "" when there is none.
func localSourceDir(appDir, cid, appID string) string {
	leaf, err := apps.YAMLFilename(appDir, cid, appID)
	if err != nil {
		return ""
	}
	return sourceDirIn(filepath.Join(appDir, leaf))
}

func sourceDirIn(yamlPath string) string {
	app, err := apps.LoadLocalApp(yamlPath)
	if err != nil {
		return ""
	}
	return app.SourceDir
}

// pullCode resolves the target archive (latest if codeVersion is empty),
// streams it down, and extracts into folder. Returns nil entry + a
// non-nil skip when there is no source, also when none was ever uploaded.
func pullCode(svc *apps.Service, appID, cid, appDir string, folder codeFolder, codeVersion string) (*pulledCodeEntry, *pullSkipEntry) {
	target, err := resolveCodeArchive(svc, appID, codeVersion)
	if err != nil {
		return nil, &pullSkipEntry{Reason: fmt.Sprintf("code: %v", err)}
	}
	if target == nil {
		return nil, &pullSkipEntry{Reason: "code: no CLI uploads recorded for this app"}
	}

	body, err := mintAndDownload(context.Background(), svc, appID, target.CliUploadID)
	if err != nil {
		return nil, &pullSkipEntry{Reason: fmt.Sprintf("code: %v", err)}
	}
	defer body.Close()

	root, err := folder.open()
	if err != nil {
		return nil, &pullSkipEntry{Reason: fmt.Sprintf("code: open %s: %v", folder.path, err)}
	}
	defer root.Close()
	written, leftOut, err := apps.ExtractTarGz(body, root, pulledFilesIn(folder, appDir, cid, appID))
	if err != nil {
		return nil, &pullSkipEntry{Reason: fmt.Sprintf("code: extract: %v", err)}
	}
	entry := &pulledCodeEntry{
		CliUploadID:  target.CliUploadID,
		PushTime:     target.PushTime,
		Size:         target.Size,
		FilesWritten: written,
		Folder:       folder.path,
	}
	var missing []string
	if len(leftOut) > 0 {
		missing = append(missing, leftOutText(leftOut))
	}
	// Record which archive this directory's source comes from so the
	// pre-deploy gate can detect upstream deploys that landed after
	// this pull. Failure here is non-fatal, the user still has the
	// extracted code; only drift detection is degraded.
	if err := apps.WriteSourceVersion(appDir, cid, appID, target.CliUploadID); err != nil {
		missing = append(missing, fmt.Sprintf("record source version: %v", err))
	}
	if len(missing) > 0 {
		return entry, &pullSkipEntry{Reason: "code: " + strings.Join(missing, "; ")}
	}
	return entry, nil
}

// leftOutText names the entries of the archive that were not unpacked because of their names.
func leftOutText(names []string) string {
	const most = 10
	var quoted []string
	for _, name := range names[:min(len(names), most)] {
		quoted = append(quoted, strconv.Quote(name))
	}
	text := "not unpacked, because the name is one that RunOS uses or has control characters: " + strings.Join(quoted, ", ")
	if len(names) > most {
		text += fmt.Sprintf(" and %d more", len(names)-most)
	}
	return text
}

// pulledFilesIn names the files that the CLI itself writes, relative to the folder of the code. The
// archive must not replace them. The folder of the app can lie below the one of the code.
func pulledFilesIn(folder codeFolder, appDir, cid, appID string) map[string]bool {
	own := apps.PulledCodeSkipPaths(cid, appID)
	files := maps.Clone(own)
	keep := func(name string) {
		if real, err := realPath(name); err == nil {
			if rel, err := filepath.Rel(filepath.Join(folder.project, folder.rel), real); err == nil && filepath.IsLocal(rel) {
				files[filepath.ToSlash(rel)] = true
			}
		}
	}
	for name := range own {
		keep(filepath.Join(appDir, filepath.FromSlash(name)))
	}
	if leaf, err := apps.YAMLFilename(appDir, cid, appID); err == nil {
		if app, err := apps.LoadLocalApp(filepath.Join(appDir, leaf)); err == nil {
			for _, name := range []string{app.SecretEnv, app.Env} {
				if name != "" {
					_, name = apps.ResolveLocalEnvPath(appDir, name, "")
					keep(name)
				}
			}
		}
	}
	return files
}

// pullIncompleteError is a pull that did not deliver all it was asked for
// (FCR 2814, 4233). The summary, which names the reasons, is already
// printed, so --json prints no second document for it.
type pullIncompleteError struct{ text string }

func (e *pullIncompleteError) Error() string { return e.text }

// checkPullComplete fails a pull whose summary holds a skipped part, and a
// source-only pull without source.
func checkPullComplete(cmd *cobra.Command, summary pullSummary, sourceOnly, jsonOutput bool) error {
	noSource := sourceOnly && !slices.ContainsFunc(summary.Apps, func(app pulledAppEntry) bool { return app.Code != nil })
	if !noSource && len(summary.Skipped) == 0 {
		return nil
	}
	cmd.SilenceUsage = true
	cmd.SilenceErrors = jsonOutput
	if noSource {
		reason := "no source was delivered"
		if len(summary.Skipped) > 0 {
			reason = strings.TrimPrefix(summary.Skipped[0].Reason, "code: ")
		}
		return &pullIncompleteError{"the source archive was not pulled: " + reason}
	}
	var missing []string
	for _, skipped := range summary.Skipped {
		if name := skipped.displayName(); !slices.Contains(missing, name) {
			missing = append(missing, name)
		}
	}
	return &pullIncompleteError{"not everything was pulled: " + strings.Join(missing, ", ") + ". The reasons are in the list above."}
}
