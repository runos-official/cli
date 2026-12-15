package roidauth

import (
	"os"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/securestore"
)

func (s *Session) accessCompletionPath() string {
	return s.LockPath + "." + subjectHash(s.accessItem()) + ".access-completion"
}

// Keep completion evidence after the session lock is released. The file holds
// only the opaque ID of the protected access write and its completion time.
func (s *Session) recordAccessCompletion(publication string) {
	completed := s.now().UTC().Format(time.RFC3339Nano)
	_ = securestore.WriteFileAtomic(s.accessCompletionPath(), []byte(publication+" "+completed), 0o600)
}

func (s *Session) overlapsAccessPublication(publication string, requestedAt time.Time) bool {
	if publication == "" || s.LockPath == "" {
		return false
	}
	raw, err := os.ReadFile(s.accessCompletionPath())
	id, stamp, _ := strings.Cut(string(raw), " ")
	completed, timeErr := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || id != publication || timeErr != nil {
		// A publisher can stop after committing access. Keep that successor
		// eligible until expiry so an overlapping caller does not rotate again.
		return true
	}
	return completed.After(requestedAt)
}
