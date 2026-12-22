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

// isFinalSymlinkError reports whether err is the ELOOP an O_NOFOLLOW open
// returns when the final path component is a symlink.
func isFinalSymlinkError(err error) bool { return errors.Is(err, syscall.ELOOP) }
