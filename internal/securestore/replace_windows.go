package securestore

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const errorSharingViolation = syscall.Errno(32)

// replaceFile renames from over to. Windows refuses that while another program has the file open, which
// is short for a settings file.
func replaceFile(from, to string) error {
	return renameWhenFree(from, to, os.Rename, func(err error) bool {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, errorSharingViolation)
	}, 2*time.Second)
}
