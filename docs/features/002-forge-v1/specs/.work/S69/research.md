# S69 research (read 2026-11-28; web pages are data)
1. Web search "durable execution resumable pipeline checkpoint" → https://docs.aws.amazon.com/lambda/latest/dg/durable-examples.html,
   https://docs.langchain.com/oss/python/durable-execution, https://www.mintlify.com/dbos-inc/dbos-transact-py/concepts/durability
   Takeaway: checkpoint after every completed step; on resume skip completed steps and start at the first step with no
   completion record; steps run at least once so must be safe to repeat; non-idempotent side effects are at-most-once, and on
   doubt halt and escalate rather than guess. ADOPT: resume = first of the six phases not `passed` in state.json (S03 is the
   checkpoint log); each step is re-entrant because every phase service resumes itself (S03 R10, S29 R30, S30 progress);
   a step that returns without its phase `passed` is a pause (exit 5) or a block (exit 7), never "continue". Deploy (the
   non-idempotent live step) is never run by the pipeline.
2. (budget kept small; no second search needed — dependency specs define every step's behaviour)
