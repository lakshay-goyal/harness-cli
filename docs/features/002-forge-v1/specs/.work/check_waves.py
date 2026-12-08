#!/usr/bin/env python3
"""Deterministic gate for the 002-forge-v1 wave plan (no model involved).

Checks, for every spec in specs/:
  1. .claude/scripts/check_spec.sh passes
  2. the header names Feature 002-forge-v1, the wave and tier from 08-workflow.md
  3. every file in section 5 is inside the spec's Owns cell (or its built/ note)
  4. no two specs of the same wave list the same file in section 5
  5. every REQ card in 08-workflow.md Coverage is named by some spec header
Usage: python3 check_waves.py [repo_root]
"""
import fnmatch
import re
import subprocess
import sys
from pathlib import Path

repo = Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
feature = repo / "docs/features/002-forge-v1"
workflow = (feature / "08-workflow.md").read_text()

rows = {}
for line in workflow.splitlines():
    m = re.match(r"\| (S\d\d) \| ([a-z0-9-]+) \| ([^|]*) \| ([^|]*) \| (\d+) \| (\w+) \| (.*) \|$", line)
    if m:
        sid, slug, reqs, deps, wave, tier, owns = m.groups()
        patterns = re.findall(r"`([^`]+)`", owns)
        patterns += [word for word in ("feature README", "features index") if word in owns]  # unquoted words
        rows[sid] = dict(slug=slug, reqs=reqs, wave=int(wave), tier=tier, owns=patterns)


def expand(pattern):
    """Turn an Owns pattern like int/services/{a,b}* into fnmatch globs."""
    pattern = pattern.replace("int/", "internal/").split(" ")[0]
    braces = re.search(r"\{([^}]*)\}", pattern)
    if not braces:
        return [pattern]
    out = []
    for option in braces.group(1).split(","):
        out += expand(pattern[: braces.start()] + option + pattern[braces.end():])
    return out


IMPLICIT_ALL = ["internal/apperrors/*_errors.go", "internal/apperrors/*_errors_test.go",
                "internal/assets/*_assets.go", "internal/assets/*_assets_test.go"]  # D16
IMPLICIT_WIRE = ["internal/cli/execute.go", "internal/cli/cli_test.go", "internal/config/config.go",
                 "internal/config/config_test.go", "Makefile", "docs/glossary.md"]  # D19
ROOTS = ("internal/", "sidecars/", "docs/", "tests/", "scripts/", ".claude/", "cmd/")
TOP_FILES = ("Makefile", "AGENTS.md", "go.mod", "go.sum", ".gitignore")


def owned(path, patterns, is_wire=False):
    if path.startswith("docs/features/002-forge-v1/built/"):
        return True
    implicit = IMPLICIT_ALL + (IMPLICIT_WIRE if is_wire else [])
    if any(fnmatch.fnmatch(path, glob) for glob in implicit):
        return True
    if path.endswith(".test.ts") and owned(path[: -len(".test.ts")] + ".ts", patterns, is_wire):
        return True
    for pattern in patterns:
        if pattern in ("feature README", "features index"):
            pattern = {"feature README": "docs/features/002-forge-v1/README.md",
                       "features index": "docs/features/README.md"}[pattern]
        for glob in expand(pattern):
            glob = glob.replace("**", "*")
            if fnmatch.fnmatch(path, glob) or fnmatch.fnmatch(path, glob + "*") or path == glob:
                return True
    return False


problems = []
files_by_wave = {}
named_cards = set()
specs = sorted((feature / "specs").glob("S[0-9][0-9]-*.md"))
specs = [s for s in specs if not s.name.endswith(".tests.md")]
seen_ids = set()
for spec in specs:
    sid = spec.name[:3]
    seen_ids.add(sid)
    text = spec.read_text()
    row = rows.get(sid)
    if row is None:
        problems.append(f"{sid}: not in 08-workflow.md")
        continue
    if spec.name != f"{sid}-{row['slug']}.md":
        problems.append(f"{sid}: file name should be {sid}-{row['slug']}.md")
    check = subprocess.run([str(repo / ".claude/scripts/check_spec.sh"), str(spec)], capture_output=True, text=True)
    if check.returncode != 0:
        problems.append(f"{sid}: check_spec failed: {check.stdout.strip().splitlines()[-1]}")
    header = "\n".join(text.splitlines()[:6])
    if "002-forge-v1" not in header:
        problems.append(f"{sid}: header does not name Feature 002-forge-v1")
    if not re.search(rf"\*\*Wave:\*\* *{row['wave']}\b", header):
        problems.append(f"{sid}: header wave differs from 08-workflow.md ({row['wave']})")
    if not re.search(rf"\*\*Tier:\*\* *{row['tier']}\b", header):
        problems.append(f"{sid}: header tier differs from 08-workflow.md ({row['tier']})")
    named_cards.update(re.findall(r"REQ-[A-Z]+\d\d", header))
    section5 = re.search(r"## 5\..*?\n(.*?)\n## 6\.", text, re.S)
    if not section5:
        continue
    for line in section5.group(1).splitlines():
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if len(cells) < 3 or not cells[0].isdigit():
            continue
        for path in re.findall(r"`?([A-Za-z0-9_./\-*{}]+\.[A-Za-z0-9]+|[A-Za-z0-9_./\-]+/\*\*?)`?", cells[1]):
            path = path.strip("`")
            if "{" in path or "}" in path:
                continue  # brace shorthand in a table cell; checked by reviewers
            if not path.startswith(ROOTS) and path not in TOP_FILES:
                continue  # relative path inside an owned folder (e.g. a template name)
            if not owned(path, row["owns"], row["slug"].startswith("wire-wave")):
                problems.append(f"{sid}: §5 changes {path}, which is not in its Owns cell")
            files_by_wave.setdefault(row["wave"], {}).setdefault(path, []).append(sid)

for wave, files in sorted(files_by_wave.items()):
    for path, owners in sorted(files.items()):
        if len(set(owners)) > 1 and not path.startswith("docs/features/002-forge-v1/built/"):
            problems.append(f"W{wave}: {path} is changed by {', '.join(sorted(set(owners)))}")

coverage = re.findall(r"^\| (REQ-[A-Z]+\d\d) \|", workflow, re.M)
for card in coverage:
    if card not in named_cards:
        problems.append(f"coverage: {card} is not named in any written spec header")
missing = sorted(set(rows) - seen_ids)

print(f"specs found: {len(specs)} of {len(rows)}")
if missing:
    print("not written yet: " + " ".join(missing))
for problem in problems:
    print("BLOCK " + problem)
print(f"check_waves: {len(problems)} problem(s)")
sys.exit(1 if problems or missing else 0)
