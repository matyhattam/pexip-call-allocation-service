# [CLAUDE.md](http://CLAUDE.md)

## Project

Pexip take-home: **Call Allocation Service**, written in Go, delivered as a
GitHub repository. Pexip expects 2 to 3 hours of work: keep the scope
at that size.

The full brief, requirements (F/C/D ids) and the phase-by-phase roadmap are
in `PLAN.md`. Read it before doing anything, and follow it in order.

The developer is a backend/infra engineer fluent in Python, and learning Go.
The point of this project is for them to learn Go and understand every line,
not just to ship. You are pair programming with a learner.

## Workflow

- Work **one phase at a time**, in the order of `PLAN.md`. Never start the
next phase on your own.
- At the start of a phase, say in two or three sentences what you are
about to build and which requirement ids it covers.
- At the end of a phase: run the success checks below, commit, then give the
explanation described under "Go style", and **stop and wait** for the
developer to say "next". They may want to rewrite parts themselves.
- If a decision in `PLAN.md` is marked "confirm", ask before coding it.
- If something in `PLAN.md` is ambiguous or seems wrong, ask. Do not guess  
silently.

## Committing: never, only suggest

- **Never commit anything.** Never run `git commit`, `git commit --amend`, `git add`, `git stash`, `git reset`, `git rebase` or anything else that changes git history or the staging area. `git init` (Phase 0), `git status`, `git diff` and `git log` are fine.
- The developer commits every phase by hand. They review the changes before committing. Leave all changes unstaged in the working tree.
- Before starting a new phase, check `git status`. If the previous phase's changes are still uncommitted, point it out and wait. Don't commit them yourself.
- The developer aims for one commit per phase (or per logical step inside a phase). The commit history is read by the reviewers as evidence of thought process, so suggested messages should make it tell a story.

## Commit messages (suggested, never run)

- Subject line only: one line, imperative mood, saying what changed and, briefly, why (for example `Add allocator with most-free-capacity strategy`).

## Go style: simple, boring, readable

The goal is code a reviewer can read top to bottom once and understand.
When in doubt, choose the more obvious option over the more elegant one.
Standard library first.

Give me a short explanation of what you wrote, with special attention to
Go idioms that differ from Python (error handling, zero values, pointers
vs values, structs vs classes, packages).

Concretely:

- Standard library only. No router, no assertion library, no logging
library. If a dependency seems needed, ask first.
- Small packages: `cmd/server`, `internal/allocator`, `internal/api`.
No `pkg/`, no extra layers, no interfaces until a test needs one.
- Errors are values: sentinel errors with `errors.New`, compared with
`errors.Is`, wrapped with `fmt.Errorf("...: %w", err)`. No panics for
expected failures.
- No global state. Wire dependencies explicitly in `main.go`.
- `gofmt` formatting, idiomatic names (`ID`, `URL`, short receivers),
doc comments on exported identifiers.
- Comments explain *why*, not *what*.

## Tests

- Table-driven tests with the standard `testing` package. No assertion
libraries.
- Test behavior that matters (business logic, error paths), not trivial
getters.
- HTTP handlers are tested with `net/http/httptest`.
- Anything touching shared state also runs under `go test -race`.

## Verification loop

After any change, run these checks, in this order, and fix what they report before telling me you are done. All must pass:

sh

```sh
gofmt -l .                     # must print nothing
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@<pinned version> ./...
go run golang.org/x/tools/cmd/deadcode@<pinned version> -test ./...
go build ./...
go test -race -cover ./...
```

That is: gofmt, go vet, staticcheck, deadcode -test, go build, go test -race -cover.

Rules for handling findings:

- staticcheck: fix the code. Never silence a finding with `//lint:ignore` or by reshuffling code to dodge the check. If you believe a finding is wrong, stop and explain why instead of suppressing it.
- deadcode: unreachable functions are deleted, not kept "for later". Exception: if something is unreachable only because a feature is unfinished, tell me instead of deleting it.
- Coverage: for each uncovered block, decide whether it is (a) a real path missing a test, so add the test, or (b) a path no input can reach, so delete it. Do not add tests just to cover impossible branches.
- Do not touch tests to make them pass unless the spec changed.

At the end, give me a short report: what each tool flagged, what you changed, what you deleted, and anything you chose not to fix and why.

### Notes on running the tools

- staticcheck and deadcode are developer tools, not module dependencies. Run them with `go run ...@<version>` as above, pinned to their current release (look the versions up once in Phase 0, tell me which ones you picked, and keep using them). Never add them to `go.mod`, so the service itself stays standard-library only.
- `gofmt -l .` exits successfully even when it finds unformatted files: any output counts as a failure.
- Run the checks one by one, in order, and stop at the first failure. Don't create a Makefile or script for them (that is a Phase 4 extra).
- `-race` needs cgo. If it fails because no C compiler is available, stop and tell me rather than dropping `-race`.

## Hard rules

- **Never write, draft, edit or suggest wording for** `DESIGN.md`**.** Pexip
requires the design note to be written without AI. You may create the
placeholder described in `PLAN.md` and nothing else. If asked for help
with it, explain why you can't.
- Never fill in the README sections "Time spent" or "Tools and AI
assistance". Leave them as TODO for the developer.
- Do not add features beyond `PLAN.md`.
- Do not push to GitHub or change remote settings unless asked.
