# S63 research (read 2026-11-28)
1. Shadow deployments — https://oneuptime.com/blog/post/2026-02-09-shadow-deployments-mirror-production-traffic/view and https://statsig.com/perspectives/shadow-deployment-comparison
   Takeaway: the shadow path must never perform side effects (stub writes); compare outputs structurally, ignore timestamps/ordering noise.
   adopt: shadow = simulation of both versions on the same window and seed, writes go to the ledger only; compare ledger effects by (fire, node, connector, operation), never by bytes or time of writing.
2. Canary abort and rollback — https://docs.openshift.com/gitops/1.13/argo_rollouts/getting-started-with-argo-rollouts.html and https://oneuptime.com/blog/post/2026-08-02-argo-rollouts-abort-vs-rollback/view
   Takeaway: aborting a canary restores the previous stable version; the rejected version stays recorded and the status must say "aborted", not "rolled back cleanly"; rollback criteria are fixed before the canary starts.
   adopt: a tripped monitor during canary reinstalls the previous files and marks the update `rolled_back` with the reason; the candidate version stays in the store as never-live. Criteria (S55 tripped, S51 failed canary) fixed before canary.
   reject: percentage traffic ramps — a local cron workflow has one run at a time; S51's "first N runs need approval" is the canary.
