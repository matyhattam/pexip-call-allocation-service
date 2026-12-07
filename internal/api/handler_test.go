package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/matyhattam/pexip-call-allocation-service/internal/allocator"
	"github.com/matyhattam/pexip-call-allocation-service/internal/api"
)

// newHandler returns a Handler backed by a, with logs discarded.
func newHandler(a *allocator.Allocator) *api.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return api.NewHandler(a, logger)
}

// do sends one request straight to the handler, without a network listener.
func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// checkResponse fails the test unless rec has the wanted status and either
// the wanted body (on success) or an error with the wanted code.
func checkResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, wantStatus, rec.Body.String())
	}
	if wantCode == "" {
		if got := strings.TrimSpace(rec.Body.String()); got != wantBody {
			t.Errorf("body = %s, want %s", got, wantBody)
		}
		return
	}

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var resp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding error body: %v", err)
	}
	if resp.Error.Code != wantCode {
		t.Errorf("error code = %q, want %q", resp.Error.Code, wantCode)
	}
	if resp.Error.Message == "" {
		t.Error("error message is empty")
	}
}

func mustRegister(t *testing.T, a *allocator.Allocator, id, region string, capacity, currentCalls int) {
	t.Helper()
	r := allocator.NodeReport{ID: id, Region: region, Capacity: capacity, CurrentCalls: currentCalls}
	if _, err := a.RegisterNode(r); err != nil {
		t.Fatalf("RegisterNode: %v", err)
	}
}

func TestPutNode(t *testing.T) {
	const valid = `{"region":"eu-west","capacity":100,"currentCalls":20}`
	const echoed = `{"id":"node-eu-1","region":"eu-west","capacity":100,"currentCalls":20}`

	tests := []struct {
		name       string
		existing   bool // register node-eu-1 before the request
		path       string
		body       string
		wantStatus int
		wantBody   string
		wantCode   string
	}{
		{name: "create", path: "/nodes/node-eu-1", body: valid, wantStatus: http.StatusCreated, wantBody: echoed},
		{name: "update", existing: true, path: "/nodes/node-eu-1", body: valid, wantStatus: http.StatusOK, wantBody: echoed},
		{name: "id in body matching path", path: "/nodes/node-eu-1", body: echoed, wantStatus: http.StatusCreated, wantBody: echoed},
		{name: "zero values are valid", path: "/nodes/node-eu-1", body: `{"region":"eu-west","capacity":0,"currentCalls":0}`, wantStatus: http.StatusCreated, wantBody: `{"id":"node-eu-1","region":"eu-west","capacity":0,"currentCalls":0}`},
		{name: "id in body differs from path", path: "/nodes/node-eu-1", body: `{"id":"other","region":"eu-west","capacity":100,"currentCalls":20}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "missing capacity", path: "/nodes/node-eu-1", body: `{"region":"eu-west","currentCalls":20}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "missing currentCalls", path: "/nodes/node-eu-1", body: `{"region":"eu-west","capacity":100}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "missing region", path: "/nodes/node-eu-1", body: `{"capacity":100,"currentCalls":20}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "negative capacity", path: "/nodes/node-eu-1", body: `{"region":"eu-west","capacity":-1,"currentCalls":0}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "malformed JSON", path: "/nodes/node-eu-1", body: `{"region":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "wrong type", path: "/nodes/node-eu-1", body: `{"region":"eu-west","capacity":"100","currentCalls":20}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "unknown field", path: "/nodes/node-eu-1", body: `{"region":"eu-west","capacity":100,"currentCalls":20,"extra":1}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "trailing data", path: "/nodes/node-eu-1", body: valid + `{}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "empty body", path: "/nodes/node-eu-1", body: "", wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "body too large", path: "/nodes/node-eu-1", body: `{"region":"` + strings.Repeat("a", 70<<10) + `"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := allocator.New()
			if tt.existing {
				mustRegister(t, a, "node-eu-1", "eu-west", 50, 0)
			}
			rec := do(t, newHandler(a), http.MethodPut, tt.path, tt.body)
			checkResponse(t, rec, tt.wantStatus, tt.wantBody, tt.wantCode)
		})
	}
}

func TestAllocateCall(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(t *testing.T, a *allocator.Allocator)
		body       string
		wantStatus int
		wantBody   string
		wantCode   string
	}{
		{
			name:       "allocates a node in the region",
			setup:      func(t *testing.T, a *allocator.Allocator) { mustRegister(t, a, "node-eu-1", "eu-west", 100, 20) },
			body:       `{"callId":"abc123","region":"eu-west"}`,
			wantStatus: http.StatusOK,
			wantBody:   `{"nodeId":"node-eu-1"}`,
		},
		{
			name:       "missing callId",
			setup:      func(t *testing.T, a *allocator.Allocator) { mustRegister(t, a, "node-eu-1", "eu-west", 100, 20) },
			body:       `{"region":"eu-west"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_input",
		},
		{
			name:       "malformed JSON",
			setup:      func(t *testing.T, a *allocator.Allocator) {},
			body:       `not json`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name: "same call in another region",
			setup: func(t *testing.T, a *allocator.Allocator) {
				mustRegister(t, a, "node-eu-1", "eu-west", 100, 20)
				mustRegister(t, a, "node-us-1", "us-east", 100, 20)
				if _, err := a.Allocate("abc123", "eu-west"); err != nil {
					t.Fatal(err)
				}
			},
			body:       `{"callId":"abc123","region":"us-east"}`,
			wantStatus: http.StatusConflict,
			wantCode:   "region_mismatch",
		},
		{
			name:       "region with no nodes",
			setup:      func(t *testing.T, a *allocator.Allocator) { mustRegister(t, a, "node-eu-1", "eu-west", 100, 20) },
			body:       `{"callId":"abc123","region":"ap-south"}`,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "no_nodes_in_region",
		},
		{
			name:       "region full",
			setup:      func(t *testing.T, a *allocator.Allocator) { mustRegister(t, a, "node-eu-1", "eu-west", 100, 100) },
			body:       `{"callId":"abc123","region":"eu-west"}`,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "no_capacity",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := allocator.New()
			tt.setup(t, a)
			rec := do(t, newHandler(a), http.MethodPost, "/calls", tt.body)
			checkResponse(t, rec, tt.wantStatus, tt.wantBody, tt.wantCode)
		})
	}
}

func TestAllocateCallAffinity(t *testing.T) {
	a := allocator.New()
	mustRegister(t, a, "node-eu-1", "eu-west", 100, 50)
	mustRegister(t, a, "node-eu-2", "eu-west", 100, 49)
	h := newHandler(a)

	body := `{"callId":"abc123","region":"eu-west"}`
	first := do(t, h, http.MethodPost, "/calls", body)
	checkResponse(t, first, http.StatusOK, `{"nodeId":"node-eu-2"}`, "")

	// node-eu-1 now has more free capacity, but the active call keeps its node.
	second := do(t, h, http.MethodPost, "/calls", body)
	checkResponse(t, second, http.StatusOK, `{"nodeId":"node-eu-2"}`, "")
}

func TestEndCall(t *testing.T) {
	a := allocator.New()
	mustRegister(t, a, "node-eu-1", "eu-west", 100, 20)
	h := newHandler(a)
	checkResponse(t, do(t, h, http.MethodPost, "/calls", `{"callId":"abc123","region":"eu-west"}`), http.StatusOK, `{"nodeId":"node-eu-1"}`, "")

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantCode   string
	}{
		// Order matters: the second delete of abc123 must fail.
		{name: "active call", path: "/calls/abc123", wantStatus: http.StatusNoContent},
		{name: "already ended", path: "/calls/abc123", wantStatus: http.StatusNotFound, wantCode: "call_not_found"},
		{name: "unknown call", path: "/calls/nope", wantStatus: http.StatusNotFound, wantCode: "call_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, h, http.MethodDelete, tt.path, "")
			checkResponse(t, rec, tt.wantStatus, "", tt.wantCode)
		})
	}
}

func TestProbes(t *testing.T) {
	h := newHandler(allocator.New())
	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			checkResponse(t, do(t, h, http.MethodGet, path, ""), http.StatusOK, `{"status":"ok"}`, "")
		})
	}
}

func TestRouting(t *testing.T) {
	tests := []struct {
		method     string
		path       string
		wantStatus int
	}{
		{method: http.MethodGet, path: "/calls", wantStatus: http.StatusMethodNotAllowed},
		{method: http.MethodPost, path: "/nodes/node-eu-1", wantStatus: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/calls/abc123", wantStatus: http.StatusMethodNotAllowed},
		{method: http.MethodPost, path: "/healthz", wantStatus: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/unknown", wantStatus: http.StatusNotFound},
	}
	h := newHandler(allocator.New())
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			if rec := do(t, h, tt.method, tt.path, ""); rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}
