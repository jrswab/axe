package budget

import (
	"sync"
	"testing"
)

// level is one tracker in a hierarchy row with its expected state.
type level struct {
	name         string
	tracker      *BudgetTracker
	wantExceeded bool
	wantUsed     int
	wantMax      int
}

func checkLevels(t *testing.T, levels []level) {
	t.Helper()
	for _, l := range levels {
		if got := l.tracker.Exceeded(); got != l.wantExceeded {
			t.Errorf("%s: Exceeded() = %v, want %v", l.name, got, l.wantExceeded)
		}
		if got := l.tracker.Used(); got != l.wantUsed {
			t.Errorf("%s: Used() = %d, want %d", l.name, got, l.wantUsed)
		}
		if got := l.tracker.Max(); got != l.wantMax {
			t.Errorf("%s: Max() = %d, want %d", l.name, got, l.wantMax)
		}
	}
}

func TestBudgetTracker_Child(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "child limit stops child not parent",
			run: func(t *testing.T) {
				root := New(100)
				child := root.Child(10)
				child.Add(6, 4)
				checkLevels(t, []level{
					{"child", child, true, 10, 10},
					{"root", root, false, 10, 100},
				})
			},
		},
		{
			name: "parent limit stops every descendant",
			run: func(t *testing.T) {
				root := New(10)
				child := root.Child(0)
				grandchild := child.Child(0)
				second := root.Child(0)
				grandchild.Add(5, 5)
				checkLevels(t, []level{
					{"grandchild", grandchild, true, 10, 0},
					{"child", child, true, 10, 0},
					{"second child", second, true, 0, 0},
					{"root", root, true, 10, 10},
				})
			},
		},
		{
			name: "grandchild tokens reach the root",
			run: func(t *testing.T) {
				root := New(0)
				child := root.Child(0)
				grandchild := child.Child(0)
				grandchild.Add(3, 4)
				checkLevels(t, []level{
					{"grandchild", grandchild, false, 7, 0},
					{"child", child, false, 7, 0},
					{"root", root, false, 7, 0},
				})
			},
		},
		{
			name: "unlimited parent, limited child",
			run: func(t *testing.T) {
				root := New(0)
				child := root.Child(5)
				child.Add(5, 0)
				checkLevels(t, []level{
					{"child", child, true, 5, 5},
					{"root", root, false, 5, 0},
				})
			},
		},
		{
			name: "limited parent, unlimited child",
			run: func(t *testing.T) {
				root := New(5)
				child := root.Child(0)
				child.Add(2, 2)
				checkLevels(t, []level{
					{"child after 4", child, false, 4, 0},
					{"root after 4", root, false, 4, 5},
				})
				child.Add(1, 0)
				checkLevels(t, []level{
					{"child after 5", child, true, 5, 0},
					{"root after 5", root, true, 5, 5},
				})
			},
		},
		{
			name: "nil parent",
			run: func(t *testing.T) {
				var root *BudgetTracker
				child := root.Child(5)
				if child == nil {
					t.Fatal("Child on nil returned nil")
				}
				child.Add(5, 0)
				checkLevels(t, []level{
					{"child", child, true, 5, 5},
				})
			},
		},
		{
			name: "Max is per tracker",
			run: func(t *testing.T) {
				root := New(50)
				child := root.Child(7)
				checkLevels(t, []level{
					{"child", child, false, 0, 7},
					{"root", root, false, 0, 50},
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestBudgetTracker_ConcurrentChildCharges(t *testing.T) {
	const (
		children      = 8
		grandPerKid   = 4
		addsPerWorker = 500
	)

	root := New(0)
	kids := make([]*BudgetTracker, children)
	grands := make([][]*BudgetTracker, children)
	for i := range kids {
		kids[i] = root.Child(0)
		grands[i] = make([]*BudgetTracker, grandPerKid)
		for j := range grands[i] {
			grands[i][j] = kids[i].Child(0)
		}
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range kids {
		wg.Add(1)
		go func(b *BudgetTracker) {
			defer wg.Done()
			<-start
			for range addsPerWorker {
				b.Add(1, 0)
			}
		}(kids[i])
		for j := range grands[i] {
			wg.Add(1)
			go func(b *BudgetTracker) {
				defer wg.Done()
				<-start
				for range addsPerWorker {
					b.Add(1, 1)
				}
			}(grands[i][j])
		}
	}
	close(start)
	wg.Wait()

	for i := range kids {
		for j, g := range grands[i] {
			if got := g.Used(); got != 1000 {
				t.Errorf("grandchild %d/%d Used() = %d, want 1000", i, j, got)
			}
		}
		if got := kids[i].Used(); got != 4500 {
			t.Errorf("child %d Used() = %d, want 4500", i, got)
		}
	}
	if got := root.Used(); got != 36000 {
		t.Errorf("root Used() = %d, want 36000", got)
	}
}
