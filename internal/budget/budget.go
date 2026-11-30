package budget

import "sync"

// BudgetTracker tracks cumulative token usage against an optional maximum.
// A tracker made by Child also charges, and is limited by, each of its
// ancestors. It is safe for concurrent use.
type BudgetTracker struct {
	mu         sync.Mutex
	maxTokens  int
	usedTokens int
	parent     *BudgetTracker
}

// New creates a BudgetTracker with the given maximum token limit.
// A maxTokens of 0 means unlimited (no budget enforcement).
func New(maxTokens int) *BudgetTracker {
	return &BudgetTracker{maxTokens: maxTokens}
}

// Child returns a budget for a Nested Run: every token added to it is also
// added to b and to each of b's ancestors, and it counts as exceeded when
// its own maximum or any ancestor's is met. maxTokens 0 means no limit of
// its own. A nil b returns a root budget, as New(maxTokens) does.
func (b *BudgetTracker) Child(maxTokens int) *BudgetTracker {
	return &BudgetTracker{maxTokens: maxTokens, parent: b}
}

// Add records token usage on b and every ancestor. Always accumulates tokens
// even when maxTokens is 0. It locks one tracker at a time.
func (b *BudgetTracker) Add(input, output int) {
	n := input + output
	for t := b; t != nil; t = t.parent {
		t.mu.Lock()
		t.usedTokens += n
		t.mu.Unlock()
	}
}

// Exceeded reports whether the budget of b or of any ancestor has been met or
// exceeded. A tracker with maxTokens 0 (unlimited) never counts as exceeded
// on its own.
func (b *BudgetTracker) Exceeded() bool {
	for t := b; t != nil; t = t.parent {
		if t.ownExceeded() {
			return true
		}
	}
	return false
}

func (b *BudgetTracker) ownExceeded() bool {
	if b.maxTokens == 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.usedTokens >= b.maxTokens
}

// Used returns the total tokens consumed so far by b and its descendants.
func (b *BudgetTracker) Used() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.usedTokens
}

// Max returns b's own maximum token budget. 0 means unlimited.
func (b *BudgetTracker) Max() int {
	return b.maxTokens
}
