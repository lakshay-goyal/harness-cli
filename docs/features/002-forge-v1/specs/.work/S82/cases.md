# S82 cases
Edge cases, EARS requirements and test plan are in ../S82-recipe-library-expansion.md §2, §6, §7 (written from the checklist: empty/blank, duplicates, keyword collisions, YAML quoting, digits, unknown ids, stale counts, injection text in recipe bodies). Matrix computed with S14's matcher rule in a scratch Ruby script over the final keyword lists: all ten sample requests win strictly, all earlier goals keep their result.
Open questions: spec §9 Q01-Q06.
