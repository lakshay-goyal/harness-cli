# 004 · forge init: git init and the FORGE.md index

## Description (as given)

> some of the points i like to highlight first. that when i perform the forge init command, then it should first git init the repo if it is not. and also should add an FORGE.md in the main project as well. and put the goal there. so whenever i am using my forge harness, then it should look into this forge.md file to gets all the context around the entire repo and where to look to get a better context about the project and where exactly it should make the changes.
>
> But this file should be suggested in 100 lines to the context will not gets bloated. and this file act as an entry point or index file for my harness.

Restated for the pipeline (agreed with the human before starting):

1. When `forge init` runs in a folder that is not yet a git repository, it first runs `git init` there.
2. `forge init` also writes a `FORGE.md` file in the project root (next to `.forge/`), containing the project goal (from `--goal`).
3. `FORGE.md` is the entry point / index file for the Forge harness: whenever Forge runs an agent (intake, research, design, build, verify fix loop, update, adopt …), that agent reads `FORGE.md` to get context about the whole repo — what the project is, where to look for deeper context, and where exactly changes should be made.
4. `FORGE.md` must stay at most 100 lines so the agent context does not get bloated; it is an index that points to other files, not a dump of everything.

## Source

Typed by the human on 2026-12-11. The human chose to start this feature now with these two points; later points become a separate feature.

## Addendum (as given, 2026-12-11, while the questions were being written)

> and hey when i run init command, then initially u can just add 10-15 lines only. and based on the project grow, my harness will automatically add more points in this md file.
> so this file act as an index file
