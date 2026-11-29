package runner

import (
	"io"

	"github.com/jrswab/axe/internal/provider"
)

// nopCloser is a no-op io.Closer for test EventStreams.
type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// makeStream creates an EventStream from a slice of events.
// After all events are consumed, it returns io.EOF.
func makeStream(events []provider.StreamEvent) *provider.EventStream {
	i := 0
	return provider.NewEventStream(nopCloser{}, func() (provider.StreamEvent, error) {
		if i >= len(events) {
			return provider.StreamEvent{}, io.EOF
		}
		ev := events[i]
		i++
		return ev, nil
	})
}
