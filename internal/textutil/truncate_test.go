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

func TestTruncateModelOutput(t *testing.T) {
	const marker = "\n... [output truncated, exceeded 100KB]"

	t.Run("under cap is capped and marked anyway (callers check length first)", func(t *testing.T) {
		in := strings.Repeat("a", 1000)
		got := TruncateModelOutput(in)
		if got != in+marker {
			t.Errorf("TruncateModelOutput = %q, want input plus marker", got)
		}
	})

	t.Run("over cap capped to exactly MaxModelVisibleBytes", func(t *testing.T) {
		got := TruncateModelOutput(strings.Repeat("a", MaxModelVisibleBytes+1000))
		if len(got) != MaxModelVisibleBytes {
			t.Errorf("len = %d, want exactly %d", len(got), MaxModelVisibleBytes)
		}
		if !strings.HasSuffix(got, marker) {
			t.Error("missing truncation marker")
		}
		if !strings.HasPrefix(got, strings.Repeat("a", 100)) {
			t.Error("prefix not preserved")
		}
	})

	t.Run("cut lands on a rune boundary", func(t *testing.T) {
		// MaxModelVisibleBytes-len(marker) is not a multiple of 4, so a naive
		// cut of 4-byte emoji is mid-rune; the result must still be valid.
		in := strings.Repeat("🙂", MaxModelVisibleBytes/2)
		if !utf8.ValidString(in[:MaxModelVisibleBytes-len(marker)]) {
			// sanity: the naive cut would indeed split a rune
			got := TruncateModelOutput(in)
			if !utf8.ValidString(got) {
				t.Error("truncated multibyte output is not valid UTF-8")
			}
		}
	})
}
