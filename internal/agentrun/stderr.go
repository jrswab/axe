package agentrun

import (
	"io"
	"sync"
)

// serializedStderr serializes concurrent writes to the one shared stderr of a
// top-level Run and its descendants. It is created once at the live boundary
// and threaded everywhere the raw writer would have gone, so individual Write
// calls from sibling goroutines dispatched in parallel never interleave.
// Per-emitter order is preserved; writes across sibling goroutines are
// serialized with unspecified relative order. Note this serializes individual
// Write calls, not whole lines: a caller that emits a line across multiple
// Write calls can still have its writes interleaved with another emitter.
// @anchor:agentrun:policy Serialize a top-level Run's shared stderr tree (self and descendants), preserving per-emitter order.
type serializedStderr struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *serializedStderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
