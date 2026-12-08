# S51 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §2, §8, §9 Q05 | Scheduled runs get no secrets: cron/launchd give a minimal environment, so any workflow with `secrets` or an llm/agent node (`ANTHROPIC_API_KEY`, S26 R25) fails as an unexplained `runtime_exit_1`, and every canary resets. | Added R39 (fail-closed preflight: missing names → `failed`/`secret_missing`, exit 9 `ErrRunSecretMissing`, names only) and R40 (deploy saves and prints `required_secrets` names, never values); `Deployment.RequiredSecrets`, DTO field, §4.8 line, E47, T31b; Q05 now says how the user supplies them (their own scheduler env) and cites PRD open question 00-prd.md:873. |
| F02 | major | R10, §4.3, Q06 | Crontab backup holds the user's whole crontab (often with their own `KEY=` lines) but was written 0644 through the Forge store. | R10 + D21: the crontab deployer writes the backup itself, mode 0600, temp file + rename; `NewCrontabDeployer(..., backupPath string)`; T08 checks mode (E48); Q06 resolved. |
| F03 | major | R19, §4.3 | Stale-lock race: two late ticks both see a stale holder, A removes and re-creates, B then removes A's fresh lock → two live runs (breaks S27 §8 "one live run"). | `RunLock.ReplaceStale(expected, content)`: compare-and-swap under exclusive-create `deploy/run.lock.takeover`; false → treated as held. D20, files row, E45, E46, T14b, T31 extended. A crash-left takeover file fails closed (warning names it). |
| F04 | major | §8, §3 | S56 §8 says "S51's runner reads `versions/live.json`"; S51 never does, and cannot (S56 is wave 7). | Decided in S51: runs read only the project folder + `deployment.json`, pinned by the spec-hash check; S63 keeps project folder = deployed version (S63:580). D19 + §8 line. Applied directly in S56 §8 (S56 is in this review set). |
| F05 | major | R28 | `approve`/`reject` resumed a run without R20: after `spec.yaml` changed, an old approval would run new code (live version immutable). | R20 now covers approve/reject; R28 applies R20 before deciding (file unchanged on refusal); E49, T40 extended. |
| F06 | minor | §4.1 | Text said unknown approval-file fields are "kept" while describing that they are dropped (and Q08 says dropped). | Fixed to "dropped". |
| F07 | minor | §8 | Wiring line passed `forgeFileStore` to `NewCrontabDeployer`. | Updated to the absolute backup path. **cross-spec: S53 must** call `adapters.NewCrontabDeployer(deployConfig.CrontabCommand, processRunner, filepath.Join(forgeDirectory, "deploy", "crontab.backup"))` (S53:173) and add `ErrRunSecretMissing` (exit 9) to the exit-code docs it owns. |
| F08 | minor | deps | Header depends on S05, S13, S27 beyond 08-workflow's S03, S04, S10, S18, S34. | All earlier waves; no wave conflict. Left (already noted in REFINEMENTS). |

Checks: names used from S03 (gates `verify_thresholds`, `simulation_accepted`, `canary_slo`, `ErrGateNotApproved`), S10 (`Parse`, `Canonical`, `NextFireTimes(schedule, location, from, until)`), S13 (`RedactText(text, scanner)`, `NewSecretScanner`), S18 (`ProcessRunner.LookPath`), S34 (`NodeRunner`, `RunSummary`, `FORGE_NODE_COMMAND`) match their §4. Owns cell covers every §5 file. Hashes bare hex. No goroutines. No CROSS-SPEC.md line targets S51. `check_spec.sh` → ok.

VERDICT: pass

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| RW2: S53 uses config.DeployerCrontab/Launchd/Fake | §4.9 | exported the three resolved deployer-name constants |

VERDICT: pass
