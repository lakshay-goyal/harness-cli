# S56 research (read 2026-11-28)

1. https://semver.org/ — normal version is X.Y.Z, non-negative integers, no leading zeros; precedence compares major, minor, patch numerically left to right; "v1.2.3" is a tag label, the semver is 1.2.3.
   adopt: parse `vMAJOR.MINOR.PATCH` strictly (leading "v" required by 06-contracts §8, no leading zeros, no pre-release/build parts), sort numerically (v1.10.0 > v1.9.0), never by string.
2. Argo Rollouts canary analysis (search: https://kube-dojo.github.io/platform/disciplines/delivery-automation/release-engineering/module-1.2-argo-rollouts/ and https://oneuptime.com/blog/post/2026-02-26-argocd-canary-analysis-prometheus/view) — promotion is gated by analysis comparing canary against stable; a failed analysis aborts and rolls back; blue-green keeps the old version so switching back is just a traffic pointer change.
   adopt: promotion decision is a pure function over recorded evidence returning every failing reason; rollback only moves the pointer (old version files stay). 
   reject: failureLimit-style tolerance (a few failed checks allowed) — PRD §8.2 says "at least as good on every metric", no tolerance; and statistical comparison (not in PRD).
3. Local fact (no fetch): LocalFileStore.WriteFile writes a temp file then renames (internal/storage/local_file_store.go:46), so a whole-file pointer rewrite is atomic.
   adopt: live.json is one small file rewritten atomically; meta.json is written last so a half-written version is never listed.
