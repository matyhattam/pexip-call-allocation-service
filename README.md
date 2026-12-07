# Call Allocation Service

A small HTTP service that routes calls to conferencing nodes. Nodes report
their capacity periodically; the service allocates each call to a node in the
requested region, keeps returning the same node for an active call, and frees
the slot when the call ends.

State is held in memory and the service runs as a single instance, as the
brief allows. Written in Go using only the standard library.

### Design decisions and trade-offs are in [DESIGN.md](DESIGN.md).

## API

| Method & path | Body | Success | Errors |
|---|---|---|---|
| `PUT /nodes/{id}` | `{"region","capacity","currentCalls"}`; `id` optional, must match the path | `201` created / `200` updated, returns the node | `400 invalid_json`, `400 invalid_input` |
| `POST /calls` | `{"callId","region"}` | `200 {"nodeId"}`, idempotent while the call is active | `400 invalid_json`, `400 invalid_input`, `409 region_mismatch`, `503 no_nodes_in_region`, `503 no_capacity` |
| `DELETE /calls/{callId}` | none | `204` | `404 call_not_found` |
| `GET /healthz` | none | `200` (liveness) | |
| `GET /readyz` | none | `200` (readiness) | |

Every error uses the same shape:

```json
{"error":{"code":"no_capacity","message":"no capacity in region: eu-west"}}
```

### Examples

```sh
# Register (201) or update (200) a node
curl -i -X PUT localhost:8080/nodes/node-eu-1 \
  -d '{"region":"eu-west","capacity":100,"currentCalls":20}'

# Allocate a call; repeating it returns the same node
curl -i -X POST localhost:8080/calls \
  -d '{"callId":"abc123","region":"eu-west"}'

# End the call
curl -i -X DELETE localhost:8080/calls/abc123
```

## Behaviour
- **Strategy:** a new call goes to the node in the requested region with the
  most free capacity. Ties go to the lowest node id, so results are
  deterministic.
- **Load accounting:** free capacity is `capacity - currentCalls - pending`,
  where `pending` counts calls allocated to the node since its last report.
  A new report replaces both numbers: the node is assumed to include those
  calls in its own `currentCalls`. A node with `currentCalls > capacity` is
  treated as full.
- **Affinity:** an active call always gets its node back, even if that node
  is now full, and repeat requests never count its load twice. The same
  `callId` in a different region is rejected with `409`.
- **Ending a call:** removes the call, so its `callId` can be allocated again
  from scratch. If the node has not reported since the allocation, its slot
  is freed immediately; otherwise the node's next report reflects it.
  

## Running locally

Requires Go 1.27.4 or later.

```sh
go run ./cmd/server
```

Configuration comes from the environment:

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | Port to listen on (all interfaces) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Node reports are logged at `debug`. |

Logs are JSON lines on stdout. `SIGINT`/`SIGTERM` trigger a graceful shutdown
(up to 10 s for in-flight requests).

### Tests

```sh
go test ./...
go test -race ./...
```

### Docker

```sh
docker build -t call-allocation-service:0.1.0 .
docker run --rm -p 8080:8080 call-allocation-service:0.1.0
```

The image is a static binary on `distroless/static`, running as a non-root
user.

### Kubernetes (kind)

The manifests in [deploy/k8s](deploy/k8s) create a Namespace, a
single-replica Deployment and a ClusterIP Service.

```sh
kind create cluster --name calls
docker build -t call-allocation-service:0.1.0 .
kind load docker-image call-allocation-service:0.1.0 --name calls
kubectl apply -f deploy/k8s/
kubectl -n call-allocation rollout status deployment/call-allocation-service
kubectl -n call-allocation port-forward svc/call-allocation-service 8080:80
```

The curl examples above then work against `localhost:8080`. Deleting the pod
resets all state, since it is held in memory. Clean up with
`kind delete cluster --name calls`.

## Project layout

```
cmd/server/          main: configuration, logging, HTTP server, graceful shutdown
internal/allocator/  in-memory nodes and calls, allocation strategy (no HTTP)
internal/api/        HTTP handlers, JSON decoding, error-to-status mapping
deploy/k8s/          Namespace, Deployment and Service manifests
Dockerfile           multi-stage build to a distroless image
```

## Tools and AI assistance

I used Claude Code (Claude Opus 5.5) as a pair programmer. I wrote
the plan and design decisions myself in a PLAN.md and a CLAUDE.md, then refined
them using Claude and following Anthropic's best practices for harnessing. 

Claude Code then implemented one phase at a time, confirming each decision I made with me
first and explaining the Go idioms along the way. Each phase was checked
against the success criteria set in PLAN.md and CLAUDE.md (formatting, vet,
tests including `-race`, build, and the Docker and kind runs), and no phase was
accepted until all of them passed. I reviewed and understood every phase, 
and would be glad to discuss it. 

I wrote the design note myself, Claude only reviewed its
English, grammar and phrasing.
