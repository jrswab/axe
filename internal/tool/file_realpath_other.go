//go:build !linux

package tool

import "os"

// openedRealPath reports that this OS does not expose the opened file's real
// path; real-path re-verification is skipped gracefully.
func openedRealPath(*os.File) (string, bool) { return "", false }
