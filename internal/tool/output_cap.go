package tool

import "github.com/jrswab/axe/internal/textutil"

// @anchor:tool-io:output-cap Fixed, default-on caps for tool input/output
// safety: read_file and list_directory return at most 100 KB model-visible
// output, and read_file reads at most 10 MiB from disk per call. There is
// deliberately no configuration surface for these limits; truncated output
// ends with the shared marker used by run_command.
const (
	maxModelVisibleBytes  = 100 * 1024
	modelTruncationMarker = "\n... [output truncated, exceeded 100KB]"
	maxReadFileDiskBytes  = 10 * 1024 * 1024
)

// truncateModelOutput caps an over-limit tool output at maxModelVisibleBytes
// in total (marker included), cutting on a rune boundary so the result stays
// valid UTF-8, and ends with the shared truncation marker.
func truncateModelOutput(s string) string {
	return textutil.TruncateBytes(s, maxModelVisibleBytes-len(modelTruncationMarker)) + modelTruncationMarker
}
