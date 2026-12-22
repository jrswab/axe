// Package textutil holds small string helpers shared by tools, memory and the runner.
package textutil

import "unicode/utf8"

// The shared model-visible output cap: read_file, list_directory,
// run_command and MCP results all return at most MaxModelVisibleBytes bytes
// (marker included), and over-limit output ends with ModelTruncationMarker.
// There is deliberately no configuration surface for these limits.
const (
	MaxModelVisibleBytes  = 100 * 1024
	ModelTruncationMarker = "\n... [output truncated, exceeded 100KB]"
)

// TruncateModelOutput caps s at MaxModelVisibleBytes in total (marker
// included), cutting on a rune boundary so the result stays valid UTF-8, and
// ends with the shared truncation marker. It always truncates and marks —
// callers that must pass under-cap input through unchanged check the length
// first.
func TruncateModelOutput(s string) string {
	return TruncateBytes(s, MaxModelVisibleBytes-len(ModelTruncationMarker)) + ModelTruncationMarker
}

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
