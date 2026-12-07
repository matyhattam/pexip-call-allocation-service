package allocator_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/matyhattam/pexip-call-allocation-service/internal/allocator"
)

// newAllocator returns an Allocator with the given nodes already registered.
func newAllocator(t *testing.T, nodes ...allocator.NodeReport) *allocator.Allocator {
	t.Helper()
	a := allocator.New()
	for _, n := range nodes {
		if _, err := a.RegisterNode(n); err != nil {
			t.Fatalf("RegisterNode(%+v): %v", n, err)
		}
	}
	return a
}

// mustAllocate fails the test if the allocation does not succeed.
func mustAllocate(t *testing.T, a *allocator.Allocator, callID, region string) string {
	t.Helper()
	nodeID, err := a.Allocate(callID, region)
	if err != nil {
		t.Fatalf("Allocate(%q, %q): %v", callID, region, err)
	}
	return nodeID
}

// wantAllocateErr fails the test if the allocation does not fail with want.
func wantAllocateErr(t *testing.T, a *allocator.Allocator, callID, region string, want error) {
	t.Helper()
	nodeID, err := a.Allocate(callID, region)
	if !errors.Is(err, want) {
		t.Fatalf("Allocate(%q, %q) = %q, %v; want error %v", callID, region, nodeID, err, want)
	}
}

func node(id, region string, capacity, currentCalls int) allocator.NodeReport {
	return allocator.NodeReport{ID: id, Region: region, Capacity: capacity, CurrentCalls: currentCalls}
}

func TestRegisterNode(t *testing.T) {
	tests := []struct {
		name        string
		existing    []allocator.NodeReport
		report      allocator.NodeReport
		wantCreated bool
		wantErr     error
	}{
		{name: "new node", report: node("eu-1", "eu-west", 100, 20), wantCreated: true},
		{name: "update existing node", existing: []allocator.NodeReport{node("eu-1", "eu-west", 100, 20)}, report: node("eu-1", "eu-west", 100, 30), wantCreated: false},
		{name: "zero capacity is valid", report: node("eu-1", "eu-west", 0, 0), wantCreated: true},
		{name: "more calls than capacity is accepted", report: node("eu-1", "eu-west", 10, 12), wantCreated: true},
		{name: "missing id", report: node("", "eu-west", 100, 20), wantErr: allocator.ErrInvalidInput},
		{name: "missing region", report: node("eu-1", "", 100, 20), wantErr: allocator.ErrInvalidInput},
		{name: "negative capacity", report: node("eu-1", "eu-west", -1, 0), wantErr: allocator.ErrInvalidInput},
		{name: "negative current calls", report: node("eu-1", "eu-west", 100, -1), wantErr: allocator.ErrInvalidInput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newAllocator(t, tt.existing...)
			created, err := a.RegisterNode(tt.report)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if created != tt.wantCreated {
				t.Errorf("created = %v, want %v", created, tt.wantCreated)
			}
		})
	}
}

func TestAllocate(t *testing.T) {
	tests := []struct {
		name     string
		nodes    []allocator.NodeReport
		callID   string
		region   string
		wantNode string
		wantErr  error
	}{
		{
			name:     "picks node with most free capacity",
			nodes:    []allocator.NodeReport{node("eu-1", "eu-west", 100, 80), node("eu-2", "eu-west", 100, 50)},
			callID:   "c1",
			region:   "eu-west",
			wantNode: "eu-2",
		},
		{
			name:     "ignores nodes in other regions",
			nodes:    []allocator.NodeReport{node("us-1", "us-east", 1000, 0), node("eu-1", "eu-west", 10, 9)},
			callID:   "c1",
			region:   "eu-west",
			wantNode: "eu-1",
		},
		{
			name:     "tie goes to lowest node id",
			nodes:    []allocator.NodeReport{node("eu-c", "eu-west", 10, 0), node("eu-a", "eu-west", 10, 0), node("eu-b", "eu-west", 10, 0)},
			callID:   "c1",
			region:   "eu-west",
			wantNode: "eu-a",
		},
		{
			name:     "skips full and over-capacity nodes",
			nodes:    []allocator.NodeReport{node("eu-1", "eu-west", 10, 10), node("eu-2", "eu-west", 10, 15), node("eu-3", "eu-west", 10, 9)},
			callID:   "c1",
			region:   "eu-west",
			wantNode: "eu-3",
		},
		{
			name:    "unknown region",
			nodes:   []allocator.NodeReport{node("eu-1", "eu-west", 10, 0)},
			callID:  "c1",
			region:  "ap-south",
			wantErr: allocator.ErrNoNodesInRegion,
		},
		{
			name:    "every node in region full",
			nodes:   []allocator.NodeReport{node("eu-1", "eu-west", 10, 10), node("eu-2", "eu-west", 0, 0), node("us-1", "us-east", 10, 0)},
			callID:  "c1",
			region:  "eu-west",
			wantErr: allocator.ErrNoCapacity,
		},
		{
			name:    "missing call id",
			nodes:   []allocator.NodeReport{node("eu-1", "eu-west", 10, 0)},
			callID:  "",
			region:  "eu-west",
			wantErr: allocator.ErrInvalidInput,
		},
		{
			name:    "missing region",
			nodes:   []allocator.NodeReport{node("eu-1", "eu-west", 10, 0)},
			callID:  "c1",
			region:  "",
			wantErr: allocator.ErrInvalidInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newAllocator(t, tt.nodes...)
			nodeID, err := a.Allocate(tt.callID, tt.region)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if nodeID != tt.wantNode {
				t.Errorf("nodeID = %q, want %q", nodeID, tt.wantNode)
			}
		})
	}
}

func TestAllocateAffinity(t *testing.T) {
	t.Run("same call returns same node and counts load once", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 2, 0))
		first := mustAllocate(t, a, "a", "eu-west")
		again := mustAllocate(t, a, "a", "eu-west")
		if again != first {
			t.Fatalf("second allocation = %q, want %q", again, first)
		}
		// Two slots: "a" took one (once), so "b" fits and "c" does not.
		mustAllocate(t, a, "b", "eu-west")
		wantAllocateErr(t, a, "c", "eu-west", allocator.ErrNoCapacity)
	})

	t.Run("active call gets its node back even when node is full", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 1, 0))
		mustAllocate(t, a, "a", "eu-west")
		wantAllocateErr(t, a, "b", "eu-west", allocator.ErrNoCapacity)
		if got := mustAllocate(t, a, "a", "eu-west"); got != "eu-1" {
			t.Fatalf("got %q, want eu-1", got)
		}
	})

	t.Run("same call in another region is rejected", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 10, 0), node("us-1", "us-east", 10, 0))
		mustAllocate(t, a, "a", "eu-west")
		wantAllocateErr(t, a, "a", "us-east", allocator.ErrRegionMismatch)
	})
}

func TestPendingLoad(t *testing.T) {
	a := newAllocator(t, node("eu-1", "eu-west", 10, 0), node("eu-2", "eu-west", 10, 0))

	// Without pending accounting every call would go to eu-1 until it reports.
	want := []string{"eu-1", "eu-2", "eu-1", "eu-2"}
	for i, wantNode := range want {
		callID := fmt.Sprintf("c%d", i)
		if got := mustAllocate(t, a, callID, "eu-west"); got != wantNode {
			t.Fatalf("Allocate(%q) = %q, want %q", callID, got, wantNode)
		}
	}

	// Both nodes now have 8 free. eu-2 reports it is idle, which replaces its
	// pending count, so it has 10 free and wins the next call.
	if _, err := a.RegisterNode(node("eu-2", "eu-west", 10, 0)); err != nil {
		t.Fatal(err)
	}
	if got := mustAllocate(t, a, "next", "eu-west"); got != "eu-2" {
		t.Fatalf("after report got %q, want eu-2", got)
	}
}

func TestEndCall(t *testing.T) {
	t.Run("frees capacity before the node reports", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 1, 0))
		mustAllocate(t, a, "a", "eu-west")
		wantAllocateErr(t, a, "b", "eu-west", allocator.ErrNoCapacity)
		if err := a.EndCall("a"); err != nil {
			t.Fatal(err)
		}
		mustAllocate(t, a, "b", "eu-west")
	})

	t.Run("does not free capacity after the node has reported", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 1, 0))
		mustAllocate(t, a, "a", "eu-west")
		// The node's report already includes call "a".
		if _, err := a.RegisterNode(node("eu-1", "eu-west", 1, 1)); err != nil {
			t.Fatal(err)
		}
		if err := a.EndCall("a"); err != nil {
			t.Fatal(err)
		}
		// The slot comes back with the node's next report, not before.
		wantAllocateErr(t, a, "b", "eu-west", allocator.ErrNoCapacity)
	})

	t.Run("ended call can be allocated again from scratch", func(t *testing.T) {
		a := newAllocator(t, node("eu-1", "eu-west", 10, 0), node("us-1", "us-east", 10, 0))
		mustAllocate(t, a, "a", "eu-west")
		if err := a.EndCall("a"); err != nil {
			t.Fatal(err)
		}
		if got := mustAllocate(t, a, "a", "us-east"); got != "us-1" {
			t.Fatalf("got %q, want us-1", got)
		}
	})

	tests := []struct {
		name   string
		setup  func(t *testing.T, a *allocator.Allocator)
		callID string
	}{
		{name: "unknown call", setup: func(t *testing.T, a *allocator.Allocator) {}, callID: "nope"},
		{
			name: "call already ended",
			setup: func(t *testing.T, a *allocator.Allocator) {
				mustAllocate(t, a, "a", "eu-west")
				if err := a.EndCall("a"); err != nil {
					t.Fatal(err)
				}
			},
			callID: "a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newAllocator(t, node("eu-1", "eu-west", 10, 0))
			tt.setup(t, a)
			if err := a.EndCall(tt.callID); !errors.Is(err, allocator.ErrCallNotFound) {
				t.Fatalf("err = %v, want %v", err, allocator.ErrCallNotFound)
			}
		})
	}
}

func TestAllocateConcurrent(t *testing.T) {
	// 5 nodes x 10 slots = 50 slots, contended by 200 goroutines.
	var nodes []allocator.NodeReport
	for i := range 5 {
		nodes = append(nodes, node(fmt.Sprintf("eu-%d", i), "eu-west", 10, 0))
	}
	a := newAllocator(t, nodes...)

	const callers = 200
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			_, err := a.Allocate(fmt.Sprintf("call-%d", i), "eu-west")
			errs <- err
		})
	}
	wg.Wait()
	close(errs)

	successes, full := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, allocator.ErrNoCapacity):
			full++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if successes != 50 || full != callers-50 {
		t.Errorf("successes = %d, no capacity = %d; want 50 and %d", successes, full, callers-50)
	}
}
