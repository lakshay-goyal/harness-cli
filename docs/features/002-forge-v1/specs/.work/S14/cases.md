# S14 cases
EARS → spec §2 R01–R20; edges → §6; tests → §7.
Edges: front matter missing / unterminated / CRLF; unknown key; duplicate yaml key; id ≠ directory; two recipes same id;
version not vX.Y.Z; default not in options; slot id repeated; leverage < 0 or ≥ 90 (would jump the PRD §8 base order);
keyword not normalized ("Follow-Up"); description > 1024 or with `<`/`>`; body blank; show unknown id (exit 3),
bad id shape `../x`, `Social/X` (exit 2); goal blank (exit 2); goal matching two recipes equally → no match;
"3x a day" must not match keyword `x` by substring; pin twice (idempotent, bytes unchanged); pin other version (exit 3);
lock pins different version/hash (exit 4); lock corrupt / unknown key / schema 2 (exit 1); lock write fails (exit 1, old file kept);
connectors/prompts entries preserved; unicode goal words.
Open: Q01 tie → no match; Q02 re-pin conflict vs update; Q03 project overrides `.forge/recipes/`; Q04 starting versions v1.0.0.
