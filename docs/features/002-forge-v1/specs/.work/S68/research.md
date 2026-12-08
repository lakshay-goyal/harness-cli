# S68 research (1 search, 2026-11-28)
1. Web search "Go composition root second scoped object graph sharing singletons" — results incl. https://pkg.go.dev/github.com/floatdrop/di (root scope for singletons, child scope per unit of work) and https://dev.to/gabrielanhaia/main-is-the-most-important-function-in-your-go-service-323 (composition root = plain function calls, no framework).
   Takeaway: build shared singletons once, make a child graph per unit of work that copies the shared pointers and builds only the scoped objects. **adopt** for CandidateServicesFactory (shared core/judge/process runner, scoped stores + services). Framework itself **reject** (no new deps, ADR 0002).
Reuses .work/S36/research.md (os/exec env last-wins) for e2e env handling.
