//go:build !unix

package tool

// noFollowFlag returns no O_NOFOLLOW equivalent on platforms without it; the
// real-path re-verification and the symlink validation before the open remain.
func noFollowFlag() int { return 0 }

// dirFlag returns no O_DIRECTORY equivalent on platforms without it; the
// ReadDir call still rejects a non-directory with its own error.
func dirFlag() int { return 0 }

// nonBlockFlag returns no O_NONBLOCK equivalent on platforms without it.
func nonBlockFlag() int { return 0 }

// isFinalSymlinkError always reports false on platforms without ELOOP.
func isFinalSymlinkError(err error) bool { return false }

// isNoReaderError always reports false on platforms without ENXIO.
func isNoReaderError(err error) bool { return false }
