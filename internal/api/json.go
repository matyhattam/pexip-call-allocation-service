package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/matyhattam/pexip-call-allocation-service/internal/allocator"
)

// maxBodyBytes caps request bodies. Real requests are well under 1 KiB.
const maxBodyBytes = 64 << 10

// decodeJSON decodes a request body into dst. It rejects bodies that are too
// large, contain unknown fields, or hold anything after the JSON object.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is empty")
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

// errorResponse is the one error shape used by every endpoint:
// {"error":{"code":"...","message":"..."}}.
type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Encoding only fails if the client has gone away.
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: errorBody{Code: code, Message: message}})
}

func writeAllocatorError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, allocator.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, allocator.ErrRegionMismatch):
		writeError(w, http.StatusConflict, "region_mismatch", err.Error())
	case errors.Is(err, allocator.ErrNoNodesInRegion):
		writeError(w, http.StatusServiceUnavailable, "no_nodes_in_region", err.Error())
	case errors.Is(err, allocator.ErrNoCapacity):
		writeError(w, http.StatusServiceUnavailable, "no_capacity", err.Error())
	case errors.Is(err, allocator.ErrCallNotFound):
		writeError(w, http.StatusNotFound, "call_not_found", err.Error())
	default:
		// Don't leak details of unexpected errors to the client.
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}
