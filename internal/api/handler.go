// Package api exposes the allocator over HTTP with JSON requests and responses.
package api

import (
	"log/slog"
	"net/http"

	"github.com/matyhattam/pexip-call-allocation-service/internal/allocator"
)

// Handler serves the Call Allocation Service HTTP API.
type Handler struct {
	alloc  *allocator.Allocator
	logger *slog.Logger
	mux    *http.ServeMux
}

// NewHandler returns a Handler that serves every route of the API.
func NewHandler(alloc *allocator.Allocator, logger *slog.Logger) *Handler {
	h := &Handler{
		alloc:  alloc,
		logger: logger,
		// Our own mux rather than http.DefaultServeMux, which is global and
		// can be modified by any imported package.
		mux: http.NewServeMux(),
	}
	h.mux.HandleFunc("PUT /nodes/{id}", h.putNode)
	h.mux.HandleFunc("POST /calls", h.allocateCall)
	h.mux.HandleFunc("DELETE /calls/{callId}", h.endCall)
	h.mux.HandleFunc("GET /healthz", h.ok)
	h.mux.HandleFunc("GET /readyz", h.ok)
	return h
}

// ServeHTTP makes Handler an http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// nodeRequest is the body of PUT /nodes/{id}. Capacity and CurrentCalls are
// pointers so a missing field (nil) can be told apart from an explicit 0.
type nodeRequest struct {
	ID           string `json:"id"`
	Region       string `json:"region"`
	Capacity     *int   `json:"capacity"`
	CurrentCalls *int   `json:"currentCalls"`
}

type nodeResponse struct {
	ID           string `json:"id"`
	Region       string `json:"region"`
	Capacity     int    `json:"capacity"`
	CurrentCalls int    `json:"currentCalls"`
}

func (h *Handler) putNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req nodeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	// The id in the body is optional, since the path already names the node.
	if req.ID != "" && req.ID != id {
		writeError(w, http.StatusBadRequest, "invalid_input", "id in body does not match id in path")
		return
	}
	if req.Capacity == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "capacity is required")
		return
	}
	if req.CurrentCalls == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "currentCalls is required")
		return
	}

	report := allocator.NodeReport{
		ID:           id,
		Region:       req.Region,
		Capacity:     *req.Capacity,
		CurrentCalls: *req.CurrentCalls,
	}
	created, err := h.alloc.RegisterNode(report)
	if err != nil {
		writeAllocatorError(w, err)
		return
	}

	// Debug level: nodes report periodically, so this line would be noisy.
	h.logger.Debug("node reported",
		"nodeId", report.ID, "region", report.Region,
		"capacity", report.Capacity, "currentCalls", report.CurrentCalls,
		"created", created)

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, nodeResponse{
		ID:           report.ID,
		Region:       report.Region,
		Capacity:     report.Capacity,
		CurrentCalls: report.CurrentCalls,
	})
}

type allocateRequest struct {
	CallID string `json:"callId"`
	Region string `json:"region"`
}

type allocateResponse struct {
	NodeID string `json:"nodeId"`
}

func (h *Handler) allocateCall(w http.ResponseWriter, r *http.Request) {
	var req allocateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	nodeID, err := h.alloc.Allocate(req.CallID, req.Region)
	if err != nil {
		h.logger.Warn("allocation failed", "callId", req.CallID, "region", req.Region, "error", err)
		writeAllocatorError(w, err)
		return
	}

	h.logger.Info("call allocated", "callId", req.CallID, "region", req.Region, "nodeId", nodeID)
	writeJSON(w, http.StatusOK, allocateResponse{NodeID: nodeID})
}

func (h *Handler) endCall(w http.ResponseWriter, r *http.Request) {
	callID := r.PathValue("callId")

	if err := h.alloc.EndCall(callID); err != nil {
		h.logger.Warn("end call failed", "callId", callID, "error", err)
		writeAllocatorError(w, err)
		return
	}

	h.logger.Info("call ended", "callId", callID)
	w.WriteHeader(http.StatusNoContent)
}

// ok answers the liveness and readiness probes. The service has no
// dependencies to check, so being able to answer is enough.
func (h *Handler) ok(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
