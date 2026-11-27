---
name: orchestrate
description: General coordination layer — fans out independent pieces of work to sub-agents (each in its own worktree if it writes code), tracks dependencies, reads their progress, and assembles one structured result. Use when a task splits into 2+ independent parts that are not a full feature (e.g. "add lint rules L0-1..L0-8", "review these 5 packages").
argument-hint: "<the overall task>"
---

# orchestrate: coordinate several agents

## Steps
1. **Split** the task into units that don't share files. Write a small table:
   `| unit | what | files | depends on | agent type | needs worktree? |`
2. **Order** them: units with no dependencies go first. At most 4 run at once.
3. **Brief** each agent like a peer: give it the goal, the exact files, the skill to follow (if any),
   what has already been ruled out, and the output format. Agents that write code get their own worktree (`feature-worktree` naming).
4. **Track**: when an agent finishes, check its output on disk. Don't trust the summary alone.
   Start the units that were waiting on it.
5. **Assemble** one result:
   ```
   | unit | result (done/blocked) | output | checks |
   ```
   Follow it with the open questions and the next step for the human.

## Rules
- Don't spawn an agent for something you can do in a couple of tool calls.
- Don't run the same work yourself while an agent does it.
- One unit = one owner. Two agents never edit the same file.
- Run `verify` once at the end, on the combined result.
