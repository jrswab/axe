//go:build unix

package tool

import (
	"errors"
	"syscall"
)

// noFollowFlag returns the open flag that refuses to follow a symlink at the
// final path component.
func noFollowFlag() int { return syscall.O_NOFOLLOW }

// dirFlag returns the open flag that requires the opened final component to
// be a directory.
func dirFlag() int { return syscall.O_DIRECTORY }

// nonBlockFlag returns O_NONBLOCK so opening a FIFO cannot block before the
// descriptor is checked for being a regular file.
func nonBlockFlag() int { return syscall.O_NONBLOCK }

// isFinalSymlinkError reports whether err is the ELOOP an O_NOFOLLOW open
// returns when the final path component is a symlink.
func isFinalSymlinkError(err error) bool { return errors.Is(err, syscall.ELOOP) }

// isNoReaderError reports whether err is the ENXIO returned when opening a
// write-only FIFO with O_NONBLOCK and no reader is present.
func isNoReaderError(err error) bool { return errors.Is(err, syscall.ENXIO) }
