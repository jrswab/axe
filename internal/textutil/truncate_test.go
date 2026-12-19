package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateBytes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"ascii within limit", "hello", 10, "hello"},
		{"ascii cut", "hello world", 5, "hello"},
		// Arabic letters are 2 bytes each: cutting at byte 3 lands mid-rune.
		{"arabic mid rune", "مرحبا", 3, "م"},
		{"arabic on boundary", "مرحبا", 4, "مر"},
		// U+1F642 is 4 bytes; any cut inside it must drop the whole emoji.
		{"emoji mid rune", "ab🙂cd", 4, "ab"},
		{"emoji kept when it fits", "ab🙂cd", 6, "ab🙂"},
		{"cjk mid rune", "你好世界", 7, "你好"},
		{"limit smaller than first rune", "🙂", 2, ""},
		{"negative limit", "abc", -1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TruncateBytes(tt.in, tt.max)
			if got != tt.want {
				t.Errorf("TruncateBytes(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("result %q is not valid UTF-8", got)
			}
		})
	}
	long := strings.Repeat("مرحبا", 5000)
	for max := 0; max < 40; max++ {
		if got := TruncateBytes(long, max); !utf8.ValidString(got) || len(got) > max {
			t.Fatalf("max=%d: invalid or too long: %q", max, got)
		}
	}
}
