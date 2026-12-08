# S72 cases (full tables in the spec)
EARS R01-R18: request shape; inputs before pipeline (failed result); RunPipeline once (mode new); envelope lines; one
result last; exit code = pipeline's; must-gap override -> no; default yes -> no; defaults-only prompter; persona
prompter (S59) + revealed ids; question/answer events for non-persona; output-schema check (exit 6, pipeline error wins);
stdout write failure (exit 1); redaction + broken-JSON replacement; stdout only envelopes; phases from CurrentState;
command arg/`--`; cancel -> stopped/10.
Edges E01-E23 in spec §6. Open questions Q01-Q06 in spec §9.
