# 06 · The agent's file tools

Topic: `read_project_file`, `grep_project`, `list_project_files`: correctness, speed on large trees, ignore rules,
binary files, symlinks and path confinement, line windows. Forge at `0058dd44`, Codex at `d6c6f22`, OpenCode (Go) at
`73ee493`, Pi at `7fd9cc8`.

## In short

Forge's agent has three read-only file tools and no write, edit or shell tool. Their safety is strong: real paths are
checked after links are resolved, secret files are refused by name, and `.env` values are hidden in Forge's own
records. The weak side is truthfulness. `grep_project` answers "no matches" for a file it never opened because it is
over 1 MiB, and `read_project_file` gives a wrong line total for a file over 4 MiB. Forge's own `.forge/` records are
searched first, so they can use up all results before the person's code is reached. Path globs, binary files and very
long lines also go wrong. Speed is fine for a normal workflow project; the avoidable cost is that grep reads up to
1 MiB of every binary file before it decides to skip it.

## How Forge works today

- **Tools.** Registered in `internal/services/agent/agent_toolbox.go:60-62`. All three only read. Files change only
  through phase tools such as `repair_spec`.
- **Confinement.** `guardProjectFilePath` refuses absolute paths, `..` and secret names (`agent_tools.go:1043-1052`).
  `guardLinkTarget` resolves links and checks the real path again (`:1056-1073`). List and grep use the same two guards
  for their start path (`agent_file_tools.go:202-219`). `filepath.WalkDir` does not follow links below it.
- **Read.** With no offset or limit, a file of at most 400 lines and 11,000 bytes comes back whole
  (`agent_file_tools.go:527-536`). Otherwise the result is a window under a header `lines a-b of N` (`:552-625`).
  Offset counts from 1. Only the first 4 MiB are scanned (`:48`, `:559`). Pipes and devices are refused before they are
  opened (`agent_tools.go:947-960`).
- **Grep.** Walks in name order and skips 19 fixed folder names, secret files, links, files over 1 MiB and binary files
  (`agent_file_tools.go:65-66`, `:411-502`). RE2, one line at a time, default 50 and at most 200 matches, 200
  characters per line, at most 5,000 searched files.
- **List.** Same walk and skips, default depth 3, at most 200 entries, then a count of what was left out (`:319-376`).
- **Result cap.** 12,000 bytes for every tool (`agent_toolbox.go:16`, `:164-167`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Read and search tools | 3 own tools | none; shell with `rg`, `sed` | `view`, `grep`, `glob`, `ls` | `read`; `grep`, `find`, `ls` |
| Search engine | Go `regexp`, one file after another | `rg` | `rg`, Go fallback | `rg`, `fd` |
| Ignore rules | 19 fixed names | `rg` defaults (.gitignore, hidden files) | `rg` defaults; fixed names in `ls` and the fallback | .gitignore through `rg` and `fd` |
| Own data folder in a search | included, comes first | not checked | hidden; `.opencode` is in the skip list | not checked |
| File too big | grep: silent skip over 1 MiB; read: first 4 MiB | depends on the command | `view` refuses over 250 KB and says so | read counts lines through the whole file |
| Binary file in read | returned as text | depends on the command | image names refused, rest as text | images attached, rest as text |
| Very long line | cut, no way forward | depends on the command | cut at 2,000 characters | separate notice with the size |
| Outside the project | refused, links resolved | OS sandbox | `view` accepts any absolute path | allowed on purpose |

Details:

- **Codex.** Prompts tell the model to use `rg` and `rg --files` (`codex-rs/core/gpt_5_2_prompt.md:250`). Its file picker
  for people follows git's ignore rules, including the repository border (`codex-rs/file-search/src/lib.rs:424-432`).
- **OpenCode (Go).** `view` checks the size first and names both numbers
  (`opencode/internal/llm/tools/view.go:153-157`), and suggests similar names for a missing file (`:119-140`). Its offset
  counts from 0 while its output counts from 1 (`:87`, `:180`). `grep` passes the pattern to `rg` without `--`
  (`grep.go:214-218`), which is the vault's `search-tool-argument-injection`.
- **Pi.** `read` counts lines while streaming and keeps only what it can show
  (`pi/packages/coding-agent/src/core/tools/read.ts:142-143`), and names the next offset (`:339`). `grep` says when lines
  were shortened (`grep.ts:351`). `find` matches a pattern with `/` against the path (`find.ts:219-260`).
- **Vault.** Notes used, all in `Failures/03-tools/`: `silent-eof-causes-paging-loop`, `binary-content-poisons-transcript`,
  `search-ignore-rules-misapplied`, `search-tool-argument-injection`, `read-path-traversal`,
  `partial-file-read-acted-on`, `search-tool-stalls-on-broad-queries`, `read-offset-index-mismatch`,
  `find-glob-semantics-mismatch`, `tool-result-misreports-facts`.

## What Forge already does well

- Links are resolved before the check, so a link named `notes.txt` that points at `.env` or out of the project is
  refused. The vault says older OpenCode only compares path text, and Pi has no check.
- Offsets count from 1 and match the header (`read-offset-index-mismatch` does not occur).
- The header always gives the range and the total, so the end of a file is stated (`silent-eof-causes-paging-loop`).
- No outside program is started, so a pattern can never become a flag, and there is nothing to download.
- A cancelled turn stops a search between two files (`agent_file_tools.go:412-414`).
- Cut lists, cut matches and the 5,000-file limit are all stated in the result.

## Findings

Measurements are from a temporary Go test that called the real toolbox through a build overlay, on 2026-12-22, on Apple
silicon. No repository file was changed. The machine was shared and very busy (load 158 to 417 when it was checked; it was
not recorded for the first round), so **wall times are too high**. CPU times are the ones to compare.

### FT-1 · Files over the size limits give a false "no matches" and a false line count

- **Problem.** `readSearchableFile` skips a file over 1 MiB and nobody records it, even when the model named exactly that
  file in `path`. `read_project_file` scans only the first 4 MiB, and an offset after that is answered with a line total
  that is wrong. No tool can read the part after 4 MiB, or search any part of a file over 1 MiB.
- **Evidence.** `internal/services/agent/agent_file_tools.go:483` (silent skip), `:441-444` (no note), `:465-477` (the
  result text), `:559-565` (total from the first 4 MiB, without the note that `:618` adds to a good read). References:
  `opencode/internal/llm/tools/view.go:153-157`; `pi/packages/coding-agent/src/core/tools/read.ts:142-143`;
  `harness-learning/Failures/03-tools/tool-result-misreports-facts.md`.
  **Measured:** a 1.2 MB file with `ERROR here` as its last line, searched for `ERROR` with `path` set to that file:
  `no matches`. A 5 MB file with 50,001 lines, read at offset 50001: `offset 50001 is past the end of the file, which has
  41944 lines`.
- **Consequence.** The agent can tell the person that an error is not in a log when it is. Files that can grow are the ones
  opened when something fails: run logs, simulation ledgers and the person's own data. The tool description mentions the
  1 MiB limit, but the result does not.
- **Fix.** (1) Count files skipped for their size and add "… 2 files over 1 MiB were not searched: a.jsonl, b.jsonl" (at
  most three names). (2) When `path` names one file, search it up to a larger limit, for example 32 MiB, line by line with
  `bufio.Reader`. (3) Raise the read scan to the same limit; `lineWindow.collect` already keeps only the wanted lines.
  (4) When the file is still cut, say "the first 32 MiB have N lines" in the error.
- **Files.** `internal/services/agent/agent_file_tools.go`, `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** `TestGrepProjectSearchesABigFileNamedInPath`, `TestGrepProjectNamesFilesTooBigToSearch`,
  `TestReadProjectFileReadsTheEndOfABigFile`.
- **Impact** medium · **Effort** S · **Confidence** high (how often real records pass 1 MiB was not measured)

### FT-2 · Forge's own records and other big folders push the person's files out of the results

- **Problem.** The walk goes in name order and stops at the match limit. `.forge/` sorts before every normal folder, so
  events, old runs and moved tool results in `.forge/context/` are searched first. Moved results are copies of earlier
  output, often of earlier searches for the same name. The list has the same weakness: it keeps the first 200 entries of
  the walk, not the top folders.
- **Evidence.** `internal/services/agent/agent_file_tools.go:144-146` and `:428-431` (walk order, stop), `:354-357` (first
  200 kept), `internal/services/agent/agent_compaction.go:29-30` (up to 500 moved results). OpenCode names its own data
  folder in its skip list (`opencode/internal/fileutil/fileutil.go:84`).
  **Measured:** with one match in `src/nodes/fetch.ts`, a default search finds it with 0 or 30 matching files in
  `.forge/context/`; with 60, all 50 results are from `.forge/context/` and the source file is missing. Five runs with 40
  matching event lines each hide it too. A project with 250 files in `data/` lists only `data/`; `src/` is not shown.
- **Consequence.** The longer a project is used, the worse its searches get. The agent pays for a page of old copies, then
  has to search again, or works from an outdated copy. The result does say it was cut, so a careful model can recover.
- **Fix.** For a search of the whole project, walk everything except `.forge`, then walk `.forge` with what is left of the
  limits; leave out `.forge/context` unless `path` points into it, and say so in the tool description and the system
  prompt. For the list, collect all matching entries, sort by depth and then name with `.forge` last, and cut to 200 after
  that. This changes what `docs/features/010-agent-memory-and-context/README.md:63` describes, so update that text. No
  recorded decision against it was found.
- **Files.** `internal/services/agent/agent_file_tools.go`, `internal/assets/agent/system_prompt.md`,
  `tests/internal/services/agent/agent_file_tools_test.go`, `docs/features/010-agent-memory-and-context/README.md`.
- **Test.** `TestGrepProjectShowsProjectFilesBeforeForgeRecords` (60 context files plus one source file),
  `TestGrepProjectSearchesContextWhenAsked`, `TestListProjectFilesShowsTopFoldersFirst`.
- **Impact** medium · **Effort** S · **Confidence** high

### FT-3 · Path globs such as `src/**/*.ts` match nothing

- **Problem.** The glob is compared with the file name only, using `filepath.Match`, which knows neither `**` nor `{a,b}`.
  These patterns pass the check and then match nothing. Same finding as TD-2 in `04-tool-design.md`; merge the two.
- **Evidence.** `internal/services/agent/agent_file_tools.go:166-174`, `:258-264`;
  `pi/packages/coding-agent/src/core/tools/find.ts:219-260`;
  `harness-learning/Failures/03-tools/find-glob-semantics-mismatch.md`. **Measured:** with `src/nodes/fetch.ts` present,
  `src/**/*.ts` and `**/*.ts` give "no files match" in the list and "no matches" in grep, and `*.{ts,tsx}` gives "no
  matches" in grep. `*.ts` works.
- **Consequence.** The agent concludes that a file or setting does not exist.
- **Fix.** The small glob-to-regexp matcher described in TD-2, used by both tools.
- **Files.** `internal/services/agent/agent_file_tools.go`, `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** A table test with these patterns for both tools.
- **Impact** medium · **Effort** S · **Confidence** high

### FT-4 · `read_project_file` returns binary files as text

- **Problem.** Only grep uses `looksBinary`. Same finding as TO-5 in `05-tool-output.md`; merge the two.
- **Evidence.** `internal/services/agent/agent_file_tools.go:492` (grep) against `:527-536` and `:552-567` (read);
  `harness-learning/Failures/03-tools/binary-content-poisons-transcript.md`. **Measured:** a 6 KB file with a SQLite header
  came back as a success with 3,001 NUL bytes, 36,023 bytes once written as JSON.
- **Consequence.** Tokens are wasted on noise that stays in the conversation. The vault records sessions of another harness
  that became unusable this way; that was not tested against OpenRouter.
- **Fix.** Check the first 8,000 bytes in both read paths and refuse with "it is a binary file".
- **Files.** `internal/services/agent/agent_file_tools.go`, `internal/services/agent/agent_tools.go`,
  `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** `TestReadProjectFileRefusesABinaryFile`, with and without `offset`.
- **Impact** low · **Effort** S · **Confidence** high

### FT-5 · A match or text far along a very long line cannot be seen

- **Problem.** Grep shows the first 200 characters of a line, not the part that matched, and read cannot go past the first
  12,000 bytes of a line. Same finding as TO-4 in `05-tool-output.md`; merge the two.
- **Evidence.** `internal/services/agent/agent_file_tools.go:459`, `:600-612`;
  `pi/packages/coding-agent/src/core/tools/read.ts:329-331`, `grep.ts:351`. **Measured:** in a one-line JSON file of about
  54 KB, a search for a word at the end returned the line without the word. Reading it said "read the rest … using offset
  and limit", and offset 2 is refused because the file has one line.
- **Consequence.** The agent can loop or give up on one-line JSON and on long records in JSON-lines files.
- **Fix.** Show about 200 characters around the match, with "…" on the cut side. For read, say the line's size and point to
  grep.
- **Files.** `internal/services/agent/agent_file_tools.go`, `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** `TestGrepProjectShowsTheMatchInsideALongLine`, `TestReadProjectFileSaysWhenOneLineIsTooLong`.
- **Impact** medium · **Effort** S · **Confidence** high

### FT-6 · Grep reads up to 1 MiB of every binary file, and those files do not count toward the file limit

- **Problem.** The whole file is read before its first 8,000 bytes are checked. A binary file is then dropped without being
  counted, so the 5,000-file limit does not bound the work in a folder of images or other binary data.
- **Evidence.** `internal/services/agent/agent_file_tools.go:491-494` (read all, then check), `:441-445` (counted only when
  searchable). **Measured:** 5,000 binary files of 900 KB: 2.68 s CPU as today, 0.43 s with the check first (in a copy of
  the loop). The real tool took about 21 s wall time for 20,000 such files on the busy machine, with no note about the limit.
- **Consequence.** A search in a folder with many images or data files keeps the person waiting for nothing. Rare in a small
  workflow project, more likely when Forge is started in a large existing folder.
- **Fix.** Read the first 8,000 bytes, stop if they look binary, then read the rest. Count every opened file toward the
  limit. Still one file after another, so ADR 0005 is not touched.
- **Files.** `internal/services/agent/agent_file_tools.go`, `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** `TestGrepProjectCountsBinaryFilesTowardTheFileCap`, with a small `MaxGrepFilesSearched`.
- **Impact** low · **Effort** S · **Confidence** high

### Speed, for reference

CPU time of a copy of today's read-and-match loop, best of 4, stopping at 5,000 searched files:

| Tree | Plain word, no match | `(foo\|bar)[a-z]+baz`, no match |
|---|---|---|
| 5,000 text files of 4 KB | 0.67 s | 0.99 s |
| 300 text files of 500 KB (about 150 MB) | 0.39 s | 3.98 s |
| 5,000 binary files of 900 KB | 2.68 s | 2.40 s |

`rg` used 0.05 to 0.53 s of CPU on the same trees for the plain word. The real `list_project_files` took 0.15 s wall time
for 20,000 files. This is good enough: these numbers justify neither a second search engine nor goroutines.

## Does not apply

- **Write and edit failures** (`edit-*`, `fuzzy-edit-*`, `concurrent-file-mutation-interleave`, the patch notes): the agent
  has no write or edit tool.
- **Flag injection and missing search programs:** no outside program is used.
- **Dropping confinement, as Pi does:** Pi's reason is that its shell can read everything anyway. Forge's agent has no shell,
  so confinement is real, and D1689 (`docs/features/007-forge-agent-session/decisions.md:6`) requires it.
- **Image attachments:** nothing in building a workflow needs them.
- **Full .gitignore support:** correct nested rules are a lot of code without a new dependency, and `.forge/.gitignore` names
  files the agent must be able to read. FT-2 removes most of the harm.
- **The guard against a file that changes while it is read:** the tools never write back what they read, so a slightly old
  window does little harm.

## Open questions

- How large do `events.jsonl` and `ledger.jsonl` get in real projects? No real project was found, so how often FT-1 happens
  is unknown.
- An empty file is returned as an empty result (measured: 0 bytes). Do all OpenRouter providers accept an empty tool message,
  and does the model understand it? "the file is empty" would be safer.
- An absolute path inside the project is refused with "only files inside the project folder can be read" (measured), which is
  not the real reason. It is unclear how often the model sees an absolute path that it would then try to read.
- `read_project_file` appears able to open `.git/config`, which can hold a token in a remote address, while grep and list
  skip `.git`. This follows from the code and was not run.
- The descriptions name 7 of the 19 skipped folders. `target` and `coverage` are not named; does a model ever miss them?
