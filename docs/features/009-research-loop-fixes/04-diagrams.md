# Diagrams · Stop the research rerun loop

Terms are from `docs/glossary.md`. Boxes name real packages and files.

## 1. Context

```mermaid
flowchart LR
  person([Person]) -->|chat| agent[forge agent<br/>services/agent]
  agent -->|run_research| research[research services<br/>facets, quote check, gaps]
  agent -->|from_scratch: confirm| person
  research -->|claims, pages, gaps| forgeFiles[(.forge/research/<br/>claims.jsonl, pages/, facets.json)]
  research -->|judge request| judgeFactory[fallback judge<br/>adapters/judge_adapter_factory.go]
  judgeFactory -->|no --model| codex[codex CLI]
  judgeFactory -->|request model| coreJudge[core judge<br/>sidecar]
  research -->|fetch| web[(web pages)]
  pipeline[forge research / new / exec<br/>services/pipeline] --> research
```

What to notice: the agent and the pipeline share one quote check, so fail-soft helps both. Codex is never
handed a model; the core judge still gets the one the caller asks for (D1709). The only new arrow to the
person is the `from_scratch` confirmation (D1713).

## 2. User flow: `run_research` in the agent

```mermaid
flowchart TD
  start[Agent calls run_research] --> scratch{from_scratch?}
  scratch -->|yes| ask[Forge asks: forget all research, N claims?]
  ask -->|no| keep[Result: nothing wiped, call without from_scratch]
  ask -->|yes| wipe[Wipe facets and claims]
  scratch -->|no| facets
  wipe --> facets[Run unfinished facets<br/>finished ones cost nothing]
  facets -->|fails| errFacets[Error: which facets failed,<br/>retry without from_scratch]
  facets --> quote[Quote check, fail-soft<br/>each claim saved at once]
  quote -->|network down / cancel| errQuote[Error: facets done, N claims saved,<br/>quote check failed, retry later]
  quote --> gaps[Gap analysis on verified claims]
  gaps -->|zero verified, judge failed| errJudge[Error: judge could not check the claims,<br/>fix the judge or retry later]
  gaps --> ok[Result: facets done, claims saved,<br/>K claims judge could not check, gaps]
  errFacets & errQuote & errJudge --> twice{same tool failed twice<br/>this turn?}
  twice -->|yes| stop[Third call not run:<br/>agent stops and tells the person]
```

What to notice: every failure after the facets names what is already done and says to retry without
`from_scratch` (R13, R14). The wipe needs the person's yes (R15). Forge itself refuses a third call of a tool
that failed twice in the turn (R18, D1714).

## 3. Sequence: one quote check run

```mermaid
sequenceDiagram
  participant Tool as agent_tools.runResearch / pipeline
  participant QV as quoteVerifierService.VerifyClaims
  participant Repo as ResearchRepository
  participant Judge as JudgeAdapter (fallback)
  participant Codex as codex CLI
  Tool->>QV: VerifyClaims(unchecked claims)
  QV->>Repo: FindClaims (saved claims, once)
  loop every claim
    QV->>QV: find quote on page (cache or fetch)
    alt judge not stopped
      QV->>Judge: Judge(request, Model = helper model)
      Judge->>Codex: codex exec (no --model)
      Codex-->>Judge: verdict or failure
      Judge-->>QV: verdict or error
      Note over QV: error: source = judge_error,<br/>3 in a row: judge stopped
    else judge stopped
      Note over QV: source = judge_error, no call
    end
    QV->>Repo: ReplaceClaims(saved + checked so far)
  end
  QV-->>Tool: checked claims (one Warn line with the judge-error count)
```

What to notice: the save moved inside the loop (R05); a judge failure no longer returns an error (R04, D1710);
only a cancel or the network stop leave the loop early, and both keep what was saved (R07, D1712).

## 4. Data model

```mermaid
classDiagram
  class Claim {
    id: string
    facet: string
    claim: string
    level: string
    sources: ClaimSource[]
    corroboration: int
    confidence: string
    status: unverified|verified|single_source|rejected
    checked_at: time
    stale: bool
    unchecked_reason: "" | judge_error  (NEW, optional)
    schema_version: 1 (unchanged)
  }
  class ClaimSource {
    url, quote, retrieved, published, primary
  }
  class ErrNoVerifiedClaims {
    ClaimsJudgeCouldNotCheck: int (NEW)
  }
  class ErrResearchStepFailed {
    FacetsDone: bool
    ClaimsSaved: int
    FailedStep: string
    Advice: string
    Err: error
  }
  Claim "1" *-- "1..*" ClaimSource
```

What to notice: the only file-format change is one optional field on a claim line in `research/claims.jsonl`
(D1719). The two error types carry what the agent needs to tell "nothing worked" from "facets are done".

## 5. State of one claim in the quote check

```mermaid
stateDiagram-v2
  [*] --> NotChecked: facet appends it (status unverified)
  NotChecked --> Verified: judge says supports (enough sources)
  NotChecked --> SingleSource: one source, load-bearing
  NotChecked --> Rejected: every quote missing
  NotChecked --> Unverified: no supported source (fetch, robots)
  NotChecked --> JudgeError: judge failed or stopped
  JudgeError --> NotChecked: next run_research picks it up
  Unverified --> NotChecked: next run_research picks it up
```

What to notice: `JudgeError` is status `unverified` plus `unchecked_reason: judge_error`, so the existing retry
rule ("send claims with a blank or unverified status", `internal/services/agent/agent_tools.go:199-203`) picks it
up with no change (R06). The research phase states themselves do not change.

## Requirement coverage

| requirement | diagram |
|---|---|
| R01, R02, R03 | 1, 3 |
| R04, R05, R07, R08 | 3, 5 |
| R06 | 5 |
| R09, R10, R11, R12 | 1, 2, 3 |
| R13, R14, R15, R16 | 2 |
| R17, R18, R19 | 2 |
| R20 | none (out of scope, D1717) |
