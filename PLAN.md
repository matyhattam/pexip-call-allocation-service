# PLAN.md: Call Allocation Service

Read `CLAUDE.md` first: it holds the rules for how to work. This file holds
*what* to build, in order. Each phase lists the requirement ids it covers,
the tasks, the checks that prove it is done, and the Go idioms to explain
at the end.

## 1. Requirements

Every phase must keep all of these true. Ids are referenced below. Commits: Claude Code never commits or stages anything, in any phase. See [CLAUDE.md](http://CLAUDE.md).

### Functional

| Id | Requirement |
|---|---|
| F1 | "Create a service called Call Allocation Service." |
| F2 | "Provide an endpoint to register or update a node." |
| F3 | Node shape: `{"id":"node-eu-1","region":"eu-west","capacity":100,"currentCalls":20}` (keep these field names) |
| F4 | "Nodes are expected to periodically report updated capacity information." |
| F5 | "Provide an endpoint that allocates a call to a node." Request `{"callId":"abc123","region":"eu-west"}`, response `{"nodeId":"node-eu-1"}` |
| F6 | "The service should select an appropriate node within the requested region." |
| F7 | "The allocation strategy is the most free capacity" |
| F8 | "If the same callId is allocated multiple times, it must always return the same node while the call remains active." |
| F9 | "Provide an endpoint to end an active call." |

### Constraints

| Id | Constraint |
|---|---|
| C1 | "State may be stored in memory only." |
| C2 | "No database is required." |
| C3 | "Assume the service runs as a single instance." (Still concurrent: net/http serves each request on its own goroutine.) |
| C4 | "Focus on clarity and simplicity over completeness." |
| C5 | "There is no expectation that the solution is production ready." |
| C6 | "please aim to spend 2-3 hours on the task." |
| C7 | Language free choice; Go chosen because Pexip's platform is mainly Go and the user wants to learn it. |

### Deliverables

| Id | Deliverable |
|---|---|
| D1 | "1 Source code 2 Dockerfile 3 Kubernetes manifests 4 Instructions for running locally 5 A short design note" |
| D2 | "Provide a Dockerfile that can be used to build and run the service." |
| D3 | "Provide Kubernetes manifests for Namespace, Deployment and Service. Assume one replica, no ingress required and no persistent storage required." |
| D4 | Design note: "important decisions, assumptions, limitations, or trade-offs" |
| D5 | "Please make a note of what you would have done next, any assumptions you made, and any areas where you would have spent more time." |
| D6 | "please write the design note yourself without AI assistance, and include a brief note describing any tools or assistance you used" |
| D7 | "Please submit your work as a GitHub repository." |

### What reviewers evaluate

Code structure and readability · API design · software engineering
fundamentals · Kubernetes understanding · operational awareness ·
communication of technical decisions. The email adds: thought process and
trade-offs matter more than completeness.

## 2. Design decisions

The developer must agree with each one he wrote. Ask once, as a short list,
before writing phase 1a code.

| # | Question | Default |
|---|---|---|
| 1 | Allocation strategy (F7) | Node in the region with the most free capacity. Ties go to the lowest node id, so results never depend on map iteration order. |
| 2 | Load accounting (F4) | Free = `capacity - currentCalls - pending`. `pending` counts calls this service allocated to the node since its last report. A new report replaces both numbers (the node is assumed to include those calls in its own count). |
| 3 | Affinity (F8) | Check active calls before capacity: an active call gets its node back even if the node is now full, and repeat allocations never double-count. |
| 4 | Same callId, different region | `409 region_mismatch` |
| 5 | Region with no registered node | `503 no_nodes_in_region` |
| 6 | Region with every node full | `503 no_capacity` |
| 7 | Ending a call (F9) | Frees its slot (if the node hasn't reported since allocation) and ends affinity. The callId can be allocated again from scratch. |
| 8 | Ending an unknown or already-ended call | `404 call_not_found` |
| 9 | Validation | id and region required, capacity and currentCalls required and `>= 0`. `currentCalls > capacity` is accepted and treated as full. |
| 10 | Stale nodes | Not handled in the minimal version; listed under "what I'd do next" (phase 4). |
| 11 | Auth | None. |

### API (confirm)

| Method & path | Body | Success | Errors |
|---|---|---|---|
| `PUT /nodes/{id}` | `{"region","capacity","currentCalls"}`, `id` optional and must match the path | `201` created, `200` updated, returns the node | `400 invalid_json`, `400 invalid_input` |
| `POST /calls` | `{"callId","region"}` | `200 {"nodeId"}` (idempotent) | `400`, `409 region_mismatch`, `503 no_nodes_in_region`, `503 no_capacity` |
| `DELETE /calls/{callId}` | none | `204` | `404 call_not_found` |
| `GET /healthz` | none | `200` | |
| `GET /readyz` | none | `200` | |

One error shape everywhere: `{"error":{"code":"...","message":"..."}}`.

## 3. Phases

### Phase 0: repository and module

**Covers:** C4, C7, D1.1, D7.

Tasks:

1. `git init`, then `go mod init github.com/matyhattam/pexip-call-allocation-service`. The module path must match the repo.
2. Create the layout below, with a `main.go` that compiles, plus a `.gitignore`.
   ```
     cmd/server/main.go
     internal/allocator/
     internal/api/
     deploy/k8s/
   ```

Done when: `go build ./...` and `go vet ./...` pass.

Explain at the end: modules vs pyproject/virtualenv, a package is a directory, exported means Capitalised, what `internal/` enforces, why everyone uses `gofmt`.

### Phase 1a: allocation core (most important phase)

**Covers:** F4, F6, F7, F8, F9 · C1, C2, C3, C4. Implements decisions 1 to 9.

Tasks:

1. `internal/allocator`: a `NodeReport` type, an `Allocator` struct holding nodes and active calls in maps, guarded by one `sync.Mutex`.
2. Methods: `RegisterNode(NodeReport) (created bool, err error)`, `Allocate(callID, region string) (nodeID string, err error)`, `EndCall(callID string) error`.
3. Exported sentinel errors: `ErrInvalidInput`, `ErrNoNodesInRegion`, `ErrNoCapacity`, `ErrRegionMismatch`, `ErrCallNotFound`.
4. Table-driven tests, plus one concurrency test.

Done when `go test -race ./...` is green and the tests cover:

- the strategy picks the right node, only within the region, with deterministic ties
- unknown region and full region return their distinct errors
- the same callId twice returns the same node, counts load once, and works even when the node is full
- the same callId in another region returns `ErrRegionMismatch`
- calls allocated between reports spread across nodes, a new report replaces the pending count
- ending a call frees capacity before the next report, but not after the node has reported
- ending an unknown call, or ending twice, returns `ErrCallNotFound`
- invalid node reports are rejected
- 200 concurrent allocations against 50 slots give exactly 50 successes

List pitfalls to avoid

Explain at the end: structs + methods vs classes, pointer receivers, errors as values vs exceptions, `errors.Is`, zero values, maps and their traps, `sync.Mutex` + `defer` vs `with lock:`, why "single instance" still means concurrent, table-driven tests vs `pytest.mark.parametrize`, `-race`.

### Phase 1b: HTTP API

**Covers:** F2, F3, F5, F6, F9 · C4. Implements the API table.

Tasks:

1. `internal/api`: a `Handler` with its own `http.NewServeMux()` and Go 1.27+ method patterns (`"PUT /nodes/{id}"`, `r.PathValue`).
2. Strict JSON decoding helper: `http.MaxBytesReader`, `DisallowUnknownFields`, reject trailing data.
3. Request structs with JSON tags. Use pointer fields for `capacity`/`currentCalls` so a missing field is distinguishable from 0.
4. One function that maps allocator errors to status codes, and one `writeError` helper.
5. Log one structured line per allocation, failure and end of call (`callId`, `region`, `nodeId`).
6. `httptest` tests: a happy path per endpoint, validation errors, every error code, affinity, 405 on a wrong method.

Done when: all handler tests pass, and every row of the API table is covered by a test.

List pitfalls to avoid.

Explain at the end: `net/http` vs FastAPI (no automatic validation), struct tags vs pydantic aliases, the zero-value trap in JSON decoding, `httptest` vs `TestClient`, handler signature.

### Phase 1c: main.go and operational basics

**Covers:** F1 · C3, C5.

Tasks:

1. Config from env: `PORT` (default 8080), `LOG_LEVEL` (default info).
2. `log/slog` JSON logger.
3. `http.Server` with `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`, listening on `":"+port` (all interfaces).
4. Graceful shutdown: `signal.NotifyContext` on SIGINT/SIGTERM, then `Shutdown` with a 10s timeout. Treat `http.ErrServerClosed` as normal.

Done when: `go run ./cmd/server` serves the curl examples from the API table, and Ctrl-C logs "shutting down" then exits 0.

Explain at the end: goroutines and channels as used here, `context` for cancellation, why SIGTERM handling matters in Kubernetes, `defer`.

### Phase 2: Dockerfile

**Covers:** D1.2, D2.

Tasks:

1. Multi-stage `Dockerfile`: a pinned `golang:<version>` builder, `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`, copy `go.mod` before the source for layer caching, final stage `gcr.io/distroless/static-debian12:nonroot`, `USER nonroot:nonroot`, `EXPOSE 8080`.
2. `.dockerignore` (`.git`, `deploy/`, markdown, build output).

Done when: `docker build -t call-allocation-service:0.1.0 .` succeeds; `docker run --rm -p 8080:8080 call-allocation-service:0.1.0` serves the curl examples; the image is small and runs as non-root (`docker inspect`).

Explain at the end: static binary vs Python image, why CGO is disabled, distroless vs scratch.

### Phase 3: Kubernetes manifests, tested on kind

**Covers:** D1.3, D3 · C1, C3.

Tasks:

1. `deploy/k8s/00-namespace.yaml`, `10-deployment.yaml`, `20-service.yaml` (numbered so `kubectl apply -f deploy/k8s/` creates the namespace first). Namespace `call-allocation`.
2. Deployment: `replicas: 1`, `strategy: Recreate`, recommended `app.kubernetes.io/*` labels, image `call-allocation-service:0.1.0` with `imagePullPolicy: IfNotPresent`, a named port `http`, readiness probe on `/readyz`, a lenient liveness probe on `/healthz` (restarts wipe state), resource requests plus a memory limit, `terminationGracePeriodSeconds` above the 10s shutdown, pod and container `securityContext` (non-root, read-only root filesystem, no privilege escalation, drop ALL capabilities, RuntimeDefault seccomp), `automountServiceAccountToken: false`.
3. Service: `ClusterIP`, port 80 to `targetPort: http`.

Done when, on the developer's machine:

```sh
kind create cluster --name calls
docker build -t call-allocation-service:0.1.0 .
kind load docker-image call-allocation-service:0.1.0 --name calls
kubectl apply -f deploy/k8s/
kubectl -n call-allocation rollout status deployment/call-allocation-service
kubectl -n call-allocation get endpoints   # must list the pod
kubectl -n call-allocation port-forward svc/call-allocation-service 8080:80
# curl examples work; then delete the pod and confirm state is reset
```

Explain at the end: Namespace / Deployment / ReplicaSet / Pod / Service compared with docker-compose, labels and selectors, liveness vs readiness, Recreate vs RollingUpdate for in-memory state, why `:latest` breaks on kind.

### Phase 3b: README and design note placeholder

**Covers:** D1.4, D5, D6.

Tasks:

1. `README.md`: what the service is; the API table with curl examples and the error shape, a short behaviour summary (strategy, load accounting, affinity, ending calls), how to run with Go, how to run the tests, Docker, and kind (the commands from phase 3); the project layout, "Tools and AI assistance: TODO".
2. `DESIGN.md`: a **placeholder only**, saying it must be written by the developer without AI, max one page.

Done when: a fresh clone (`git clone . /tmp/fresh && cd /tmp/fresh`) followed by the README alone builds, tests and serves the curl examples.
