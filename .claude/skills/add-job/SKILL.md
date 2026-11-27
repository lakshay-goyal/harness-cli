---
name: add-job
description: Adds long-running or background work (a pipeline phase run, a scheduled check, a retryable task) as a Job object with a lifecycle note, registration, an idempotency rule and tests. Use when work must run outside a single quick command, can be retried, or is scheduled.
argument-hint: "<job name and what it does>"
---

# add-job: background or retryable work

There are no jobs yet. **The first job also creates the job runner. Keep it simple.**

## The shape (Command pattern)
```go
// internal/jobs/job.go: created by the first job, then reused
type Job interface {
    Name() string                 // "research-phase"
    Run(jobContext context.Context) error
}
```
- One file per job: `internal/jobs/<name>_job.go` with `New<Name>Job(dependencies…)`.
- A job calls services. It never touches repositories or files directly.

## Steps
1. Write a **lifecycle note** at the top of the job file: when it is started, what it reads, what it writes,
   what happens on a crash halfway, and whether it is safe to re-run.
2. Make it **idempotent**: running it twice with the same input must not repeat a side effect.
   Store a key (for example in `.forge/state.json`) before the effect and the result after it.
3. Respect `context.Context` cancellation. Use no goroutines unless the spec says why.
4. Register it in `internal/app/app.go` (a `Jobs` field), and add the command that starts it (`add-command`).
5. Tests: the happy path, a crash then a re-run (no double effect), and cancellation.

## Checks
```bash
go test ./internal/jobs/...
grep -n "<Name>Job" internal/app/app.go
make verify
```
