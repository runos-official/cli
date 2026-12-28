package securestore

import "time"

// renameWhenFree renames a file, and tries again while busy says that it is in use, for at most limit.
func renameWhenFree(from, to string, rename func(from, to string) error, busy func(error) bool, limit time.Duration) error {
	end := time.Now().Add(limit)
	for wait := time.Millisecond; ; wait = min(2*wait, 10*time.Millisecond) {
		err := rename(from, to)
		if err == nil || !busy(err) || time.Now().Add(wait).After(end) {
			return err
		}
		time.Sleep(wait)
	}
}
