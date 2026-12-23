package update

// SetReleaseForTest points the downloads at a fake release server, the digest registry at its
// /validated path and the replaced binary at a scratch file, and restores both when the test ends. Exported because the `cmd` package's update
// tests need it; it has no other caller.
func SetReleaseForTest(t interface{ Cleanup(func()) }, releaseBaseURL, executable string) {
	previousBase, previousRegistry, previousExe := cdnBaseURL, registryBaseURL, executablePath
	cdnBaseURL, registryBaseURL = releaseBaseURL, releaseBaseURL+"/validated"
	executablePath = func() (string, error) { return executable, nil }
	t.Cleanup(func() { cdnBaseURL, registryBaseURL, executablePath = previousBase, previousRegistry, previousExe })
}
