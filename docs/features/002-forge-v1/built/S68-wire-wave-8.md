# S68 wire-wave-8: what was built

Wave 8 (S62 to S67) is wired into the App and the root command. No wave 8 file was edited.

## Commands now registered
`forge verify` (now with the fix loop and `--fix-budget`), `forge update`, `forge adopt`, `forge claims recheck`,
`forge bench run`, `forge bench score`. `forge deploy` re-checks claims first (exit 7 when a bound claim changed).
`forge bench ab`, `forge new`, `forge resume` and `forge research` come with S71.

## Files
- `internal/app/app.go`: `addWaveEightServices` (fix loop, claim re-check, adopt, bench runner and scorecard, update,
  deploy wrapper last), the `candidateServicesFactory` (`OpenWorkspace`), `newApplication` (shared by the live and
  candidate App), `App.CurrentTime`, two new repositories (`blockedReportRepository`, `benchRunRepository`).
- `internal/cli/root_command.go`: registers the commands above; `benchCommand` is built once as a variable.
- Tests (from the test stage): `internal/cli/cli_test.go`, `tests/e2e/wave_08_e2e_test.go`.

## Rules worth knowing
- A bad `FORGE_FIX_*` setting builds a stand-in fix loop: `forge verify` exits 2, every other command works.
- A candidate App (update workspace) shares the live process runner, core and judge adapters, so one sidecar runs.
- `OpenWorkspace` refuses blank, absolute, escaping folders and folders that clean to FORGE_DIR itself (exit 2).
- `forge update` installs through the unwrapped deploy service (Q02); only `forge deploy` is claim-checked.
- The claim-check wrapper is not applied over the bad-`FORGE_DEPLOYER` stand-in, so that setting error (exit 2)
  is still reported first.

## Try it
`make build && ./bin/forge bench --help` lists `run` and `score`; `FORGE_FIX_MAX_TRIES=99 ./bin/forge verify` exits 2.
