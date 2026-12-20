// Package textutil holds small string helpers shared by tools, memory and the runner.
package textutil

import "unicode/utf8"

// TruncateBytes returns s cut to at most max bytes, backing up to the nearest
// rune boundary so a multi-byte character is never split. Splitting one would
// leave invalid UTF-8 that providers reject or that JSON encoding rewrites
// to U+FFFD.
func TruncateBytes(s string, max int) string {
	if max < 0 {
		max = 0
	}
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
