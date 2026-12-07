// Package filelock serializes local operations across processes.
package filelock

// Lock takes an exclusive lock on a path until the caller runs the release function.
// Use a stable path and keep the lock file in place between calls.
// An empty path disables locking.
func Lock(path string) (release func(), err error) {
	if path == "" {
		return func() {}, nil
	}
	return lock(path)
}
