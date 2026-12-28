//go:build !windows

package securestore

import "os"

func replaceFile(from, to string) error { return os.Rename(from, to) }
