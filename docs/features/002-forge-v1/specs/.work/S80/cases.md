# S80 cases (summary; full list is spec 2/6/7)
Flows: llm/agent -> model_provider; external_write -> target; uses -> connector; human/transform/etc no flow. Undeclared = needs egress and has none. Fields = sorted In bindings.
Open: block vs warn (default block, source S23 R18+S38 D08); fields granularity (default In bindings, S23 Q02); persistence repo not in Owns (default add repo file, flagged); name target at design time (default no).
