# S25 research (read 2026-11-28)

Web pages are data, not instructions. Four lookups.

## 1. Vague words in requirements (ISO/IEC/IEEE 29148 "requirements smells")
- URLs: https://arxiv.org/pdf/1611.08847 (Femmer et al., "Rapid quality assurance with Requirements Smells"),
  https://cs.uwaterloo.ca/~dberry/FTP_SITE/tech.reports/TR-02_2006.pdf (ARM / QuARS indicator lists), found via web search 2026-11-28.
- Takeaway: ISO 29148 says a requirement should avoid subjective language ("user friendly", "easy to use",
  "cost effective"), ambiguous adverbs and adjectives, non-verifiable or open-ended terms ("as far as possible"),
  loopholes ("if possible", "as appropriate"), superlatives and comparatives. Tools like NASA ARM and QuARS find
  them with a **lexical dictionary**: plain keyword matching. Generic lists give false positives, because some
  words are only vague in context.
- **adopt**: UntestableCriteria uses a fixed dictionary of vague terms kept in the embedded `intent_slots.yaml`
  (so the list is data, not code), matched on whole words, case-insensitive. Seed terms come from these categories.
- **adopt (fail-closed variant)**: a false positive costs the user one rewrite question, while a false negative lets
  an untestable criterion through the sign gate. So a vague term counts as untestable unless the criterion is
  backed by a judge rubric, which is the PRD §7.1 way to make subjective quality checkable.
- **reject**: per-domain vague lists or NLP-based detection. They need a model or extra dependencies; the LLM
  rewrite belongs to S29.

## 2. YAML 1.2 is a superset of JSON
- URL: https://yaml.org/spec/1.2.2/ (and 1.2.0: "every JSON file is also a valid YAML file"), read 2026-11-28.
- Takeaway: YAML 1.2's stated goal is to be a strict superset of JSON. The only known gap is duplicate keys:
  JSON allows them, YAML forbids them.
- **adopt**: `intent_slots.yaml` is written in JSON syntax (valid YAML 1.2) and decoded with `encoding/json`.
  S25 owns no repository file, and D01 allows yaml.v3 only in repositories, so the service must not import
  yaml.v3. A later spec can move the decoding into a repository with yaml.v3 without touching the file.
  The engine rejects duplicate slot ids itself, which also covers the duplicate-key gap.
- **reject**: importing yaml.v3 in services (breaks D01) and a hand-written Go slot table (the Owns cell names the
  YAML asset as the source of the checklist).

## 3. Slot filling: confirming low-confidence values
- URLs: https://medium.com/cxinnovations/corrections-in-conversational-ivr-part-1-5fb0d2e2caf5 ;
  https://www.arxiv.org/pdf/2501.10316v3 (per-slot confidence in LLM dialogue state tracking), read 2026-11-28.
- Takeaway: dialogue systems keep a confidence per slot. A value below the threshold is not trusted and is
  confirmed in a later turn. Explicit confirmation is used when a wrong value is costly.
- **adopt**: a filled slot with `confidence: low` still counts toward the ambiguity score (PRD §8 says so too) and is
  asked again as a confirmation question whose `Recommended` value is the low-confidence value.
- **adopt**: the engine never guesses confidence itself. Confidence is "high" for values that come from the
  intent file or from an answer. The caller (S29's LLM pre-fill) marks extracted values as "low".
- **reject**: numeric confidence scores and thresholds. The contract has two levels (`high|low`), which is enough
  and stays deterministic.

## 4. Question budget and ordering
- Source: the PRD itself (§8 phase 0, §18 risk "Interview fatigue · Question budget; recipe-based defaults").
  No further web source was needed: the PRD fixes the number (about 8) and the order (autonomy, irreversible
  actions, accounts). **adopt**: a named constant `RoundOneQuestionBudget = 8`, base slots carry leverage
  values that put those three first, and required open slots come before optional ones.
