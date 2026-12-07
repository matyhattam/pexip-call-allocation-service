# Design note
## Context and scope
The Call Allocation Service decides which conferencing node hosts each call.
Nodes push capacity reports. Clients request a node per call, get the same node
back while the call is active, and release it when the call ends. The service 
makes this decision, it never contacts nodes. As the brief allows, state is
in memory and there is a single instance. I assume every call costs one unit of
capacity.

## Choosing a node
One rule drives this section: an overloaded node degrades every call it hosts,
while a rejected call affects one caller. Errors should lean toward rejecting 
a call rather than overloading a node. The design does this in every case but one.

**Strategy.** The service picks the node in the requested region with the most
free slots (capacity minus estimated load). Ties go to the lowest node ID, so
results don't depend on Go's random map order. Spreading load keeps headroom for
bursts and limits the calls lost when a node fails. A full region returns a
`503 no_capacity` instead of spilling into another region, which the brief rules
out. Bin packing suits a cost-driven deployment better but it concentrates risk. 

**Estimating load.** Reports are periodic, so between reports the service adds
its own allocations: estimated load = reported `currentCalls` + calls allocated (pending) since the last report. Reports are the source of truth and `pending` only covers the gap between them:
A new report replaces both, since it should already include them. Most
errors are safe: a call that never joins, or ends early, makes a node look
busier until the next report. The unsafe case is a report taken just before an
allocated call connects. It resets the counter and hides that call for up to one
report interval, which I accept here.

## Call lifecycle
**Affinity.** A map of `callId` to node, region and the node's
`reportCount` at allocation time. `POST /calls` checks this map before capacity, so an active call
gets its node back even if that node has filled up, and a retry never counts
load twice. The same `callId` in another region returns `409 region_mismatch`:
a client bug is surfaced, not silently absorbed.

**Ending.** `DELETE /calls/{callId}` always removes the affinity entry but only
releases capacity if the call is still in `pending`. Each report increments
the node's `reportCount`: if it still matches the value stored with the call,
`pending` is decremented. Otherwise the call is now inside the node's own `currentCalls`, and
the next report shows the free slot. The `callId` can then be allocated again from scratch. Unknown calls
return `404`.

## API choices
`PUT /nodes/{id}` is an idempotent upsert, which fits periodic reports (`201`
then `200`). Missing numbers are rejected rather than read as 0. Capacity
failures are `503` because they are temporary, with separate codes for "no node
in region" and "region full" so misconfiguration and load can be told apart.
One JSON error shape everywhere, the full table is in the README.

## Running it
One mutex guards all state, since single instance does not mean single
threaded: `go test -race` covers concurrent allocation. After a restart, load
recovers within one report interval, but affinity is lost: nodes report counts,
not call IDs. In-memory state also shapes the Deployment: one
`Recreate` repica rolling update would briefly run two diverging states
behind one Service, and a lenient liveness probe, because a restart wipes every
active call. SIGTERM triggers a graceful shutdown within the grace period.

## Trade-offs and limitations
A node that stops reporting keeps receiving calls, a report TTL is the first
fix. The report race and lost affinity share one fix: nodes report their active
call IDs, so `pending` is confirmed call by call and affinity can be rebuilt.
Scaling out means moving state to a shared store, then rolling updates.
Weighted call cost (audio, video, HD), per-region metrics, and more would follow.