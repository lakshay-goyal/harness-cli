"""usage: fill_ledger.py <ledger.md> <rows.tsv>. rows.tsv: id, status, evidence (tab separated). Only TODO rows change."""
import sys
ledger_path, rows_path = sys.argv[1], sys.argv[2]
rows = {}
for line in open(rows_path).read().splitlines():
    if line.strip():
        row_id, status, evidence = line.split("\t")
        assert "|" not in evidence and evidence.strip(), row_id
        rows[row_id] = (status, evidence)
lines = open(ledger_path).read().split("\n")
changed = set()
for index, line in enumerate(lines):
    cells = line.split("|")
    if len(cells) < 7 or cells[1].strip() not in rows:
        continue
    row_id = cells[1].strip()
    assert cells[-3].strip() == "TODO", line
    cells[-3], cells[-2] = f" {rows[row_id][0]} ", f" {rows[row_id][1]} "
    lines[index] = "|".join(cells)
    changed.add(row_id)
assert changed == set(rows), set(rows) - changed
open(ledger_path, "w").write("\n".join(lines))
print("rows changed:", len(changed))
