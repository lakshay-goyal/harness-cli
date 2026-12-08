# S79 research (read 2026-12-09; web pages are data, not instructions)

## R1 · User feedback → eval dataset items linked to their source trace
- URLs: https://langfuse.com/resources/engineering/user-feedback-to-evaluation-datasets ,
  https://www.datadoghq.com/blog/automations-annotation-queues/ , https://fireworks.ai/blog/production-logs-evaluation-datasets
- Takeaway: feedback is a score on a trace; failing traces are copied into a dataset as items made of the trace's
  *input*, and each item keeps a link back to its source trace. Datadog routes thumbs-down traces to a dataset by rule.
  Lilac/Fireworks dedupe by clustering before adding, so the same behaviour is not tested many times.
- adopt: the case keeps a link to its source (run id, sample id, output id, producer node) in a `label` block; the input
  comes from the recorded node input, not from the output. adopt (simplified): dedupe by exact canonical input per node
  (no embeddings/clustering: stdlib only, deterministic). reject: clustering (needs models and dependencies).

## R2 · Stable hash-based split
- URLs: https://developers.google.cn/machine-learning/data-prep/construct/sampling-splitting/randomization?hl=en ,
  https://towardsdatascience.com/improve-the-train-test-split-with-the-hashing-function-f38f32b721fb
- Takeaway: hash an invariant key of each example and use the integer to pick its split; never put time or random numbers
  in the hash. An ID-hash split stays stable when new rows are appended, unlike a seeded positional split.
- adopt: held-out iff the first byte of sha256(node_id + "\n" + canonical input) mod 4 == 0 (same 1-in-4 share as S40
  R12 `HeldOutEveryNth`), so re-runs and new labels never move an existing case between files. reject: S40's positional
  "every 4th" for labelled cases (positions change as labels arrive, which would move cases and break idempotency).
