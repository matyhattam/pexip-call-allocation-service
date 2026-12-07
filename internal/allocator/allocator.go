// Package allocator holds the in-memory state of nodes and active calls,
// and decides which node a call is allocated to.
package allocator

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrNoNodesInRegion = errors.New("no nodes in region")
	ErrNoCapacity      = errors.New("no capacity in region")
	ErrRegionMismatch  = errors.New("call is active in another region")
	ErrCallNotFound    = errors.New("call not found")
)

// NodeReport is the capacity information a conferencing node sends
// periodically. Each report replaces the previous one for the same ID.
type NodeReport struct {
	ID           string
	Region       string
	Capacity     int
	CurrentCalls int
}

// node is the Allocator's view of a node: its last report plus the calls
// allocated to it since then (pending).
type node struct {
	report NodeReport

	// pending counts calls allocated to this node since its last report.
	// The node will include them in its next report, so a report resets it.
	pending int

	// reportCount increases on every report. A call remembers the value at
	// allocation time, so EndCall can tell whether that call is still
	// counted in pending or already part of the node's own currentCalls.
	reportCount int
}

func (n *node) free() int {
	return n.report.Capacity - n.report.CurrentCalls - n.pending
}

type call struct {
	nodeID      string
	region      string
	reportCount int
}

// Allocator assigns calls to nodes. It is safe for concurrent use.
type Allocator struct {
	mu    sync.Mutex
	nodes map[string]*node
	calls map[string]call
}

// New returns an empty Allocator.
func New() *Allocator {
	return &Allocator{
		nodes: make(map[string]*node),
		calls: make(map[string]call),
	}
}

// RegisterNode stores a node report, replacing any previous report for the
// same node ID. It reports whether the node was seen for the first time.
func (a *Allocator) RegisterNode(r NodeReport) (created bool, err error) {
	if err := validateReport(r); err != nil {
		return false, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	n, ok := a.nodes[r.ID]
	if !ok {
		a.nodes[r.ID] = &node{report: r}
		return true, nil
	}
	n.report = r
	n.pending = 0
	n.reportCount++
	return false, nil
}

func validateReport(r NodeReport) error {
	switch {
	case r.ID == "":
		return fmt.Errorf("%w: id is required", ErrInvalidInput)
	case r.Region == "":
		return fmt.Errorf("%w: region is required", ErrInvalidInput)
	case r.Capacity < 0:
		return fmt.Errorf("%w: capacity must be >= 0", ErrInvalidInput)
	case r.CurrentCalls < 0:
		return fmt.Errorf("%w: currentCalls must be >= 0", ErrInvalidInput)
	}
	// currentCalls > capacity is accepted: a busy node may briefly exceed
	// its nominal capacity, and free() treats it as full.
	return nil
}

// Allocate returns the node for callID in region. An active call always gets
// its existing node back, even if that node is now full. A new call goes to
// the node in the region with the most free capacity, ties go to the lowest
// node ID so the result never depends on map iteration order.
func (a *Allocator) Allocate(callID, region string) (nodeID string, err error) {
	if callID == "" {
		return "", fmt.Errorf("%w: callId is required", ErrInvalidInput)
	}
	if region == "" {
		return "", fmt.Errorf("%w: region is required", ErrInvalidInput)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	// Affinity is checked before capacity, so repeated requests for the
	// same call never count its load twice.
	if c, ok := a.calls[callID]; ok {
		if c.region != region {
			return "", fmt.Errorf("%w: call %s is active in region %s", ErrRegionMismatch, callID, c.region)
		}
		return c.nodeID, nil
	}

	// A linear scan is fine for the handful of nodes per region we expect.
	var best *node
	regionHasNodes := false
	for _, n := range a.nodes {
		if n.report.Region != region {
			continue
		}
		regionHasNodes = true
		if n.free() <= 0 {
			continue
		}
		if best == nil ||
			n.free() > best.free() ||
			(n.free() == best.free() && n.report.ID < best.report.ID) {
			best = n
		}
	}

	if !regionHasNodes {
		return "", fmt.Errorf("%w: %s", ErrNoNodesInRegion, region)
	}
	if best == nil {
		return "", fmt.Errorf("%w: %s", ErrNoCapacity, region)
	}

	best.pending++
	a.calls[callID] = call{
		nodeID:      best.report.ID,
		region:      region,
		reportCount: best.reportCount,
	}
	return best.report.ID, nil
}

// EndCall ends an active call. The callID can then be allocated again from
// scratch.
func (a *Allocator) EndCall(callID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	c, ok := a.calls[callID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrCallNotFound, callID)
	}
	delete(a.calls, callID)

	// Free the slot only if the node has not reported since the allocation.
	n := a.nodes[c.nodeID]
	if n.reportCount == c.reportCount {
		n.pending--
	}
	return nil
}
