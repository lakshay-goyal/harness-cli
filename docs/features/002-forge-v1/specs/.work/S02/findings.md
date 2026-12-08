# S02 findings (read 2026-11-28 at d8d6c6d)

## Exit codes
- internal/apperrors/exit_codes.go:6-12 constants 0–4; :16-27 `ExitCodeFor` (nil→0, errors.As ExitCoder, else 1).
- internal/apperrors/exit_codes_test.go:9-35 table test `TestExitCodeForEachKindOfError`.

## Storage
- internal/storage/file_store.go:15-21 interface ReadFile/WriteFile/FileExists/RootDirectory; :13-14 missing file → fs.ErrNotExist.
- local_file_store.go:11-14 perms 0o755/0o644; :39-52 WriteFile = MkdirAll + `<path>.tmp` + Rename (the `.tmp` suffix is reserved); :55-64 FileExists maps ErrNotExist→false; :67-69 fullPath = filepath.Join (cleans `./`, `a/../b`; does NOT stop `../` escaping root).
- memory_file_store.go:10-13 mutex + map; :26-35 ReadFile copies; :38-44 WriteFile copies; keys are raw strings (no Clean).
- file_store_test.go:12-17 `fileStoresUnderTest(t)` map local/memory; :19,:38 two contract tests, `for storeName, fileStore := range …` + t.Run.

## testutil
- internal/testutil/testutil.go:14 FixedTime; :17 FixedClock; :22 DiscardLogger; :27 ErrDiskFull; :31-43 FailingFileStore{} (reads + writes fail, FileExists false,nil). Used by internal/services/project_service_test.go:50.

## CLI
- internal/cli/init_command.go:16 `newInitCommand(application *app.App)`; :25 request; :28 Validate; :33 `application.ProjectService.InitProject`; :39-40 DTO + print `Created forge project %q (phase: %s)`; :45 --goal flag.
- status_command.go:13 `newStatusCommand(application *app.App)`; :19 GetProjectStatus; :26-29 four lines.
- root_command.go:11 `NewRootCommand(application *app.App)`; :16-17 SilenceErrors/SilenceUsage; :20-24 AddCommand list.
- execute.go (NOT owned): :29 `app.NewApp(appConfig)`; :36 `NewRootCommand(application)`; :48-51 `printErrorAndGetExitCode(errorOutput, err)` prints `Error: %v\n`, returns ExitCodeFor.
- cli_test.go:16-20 commandResult; :23 runForge via RunWithApp; :29-31 newTestApp → `app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), testutil.DiscardLogger())`; tests :33,:50,:61,:69.
- S03 spec D17 relies on `newStatusCommand(projectService services.ProjectService)`; S03 owns status_command_test.go and status_command.go output (wave 1).

## App / config
- internal/app/app.go:20-24 App{Config, Logger, ProjectService}; :27-31 NewApp builds LocalFileStore(ForgeDirectory); :35 NewAppWithDependencies(appConfig, fileStore, appLogger); only callers app.go:30, cli_test.go:30.
- internal/config/config.go:14-17 defaults; :20-23 env names; :29-34 Config{ForgeDirectory, LogLevel}; :37-48 Load; :51 readEnvOrDefault; :60 isAllowedLogLevel; :44 bad level → ErrInvalidInput(LogLevelEnvName, …).
- config_test.go:5 TestLoadUsesDefaultsWhenNothingIsSet uses t.Setenv.

## Build
- go.mod:3 go 1.24; :5 cobra v1.10.2; :7-10 indirect mousetrap, pflag. No yaml.
- Makefile:14 .PHONY list; :25-29 test, test-e2e; :45-47 lint NOT RUN pattern (`echo "lint: NOT RUN (golangci-lint is not installed)"`, exit 0); :49 verify = fmt-check vet build test test-e2e cover lint.
- scripts/check_coverage.sh: bash, `set -euo pipefail`, usage comment header — style to copy.
- .gitignore:1-17 ignores /bin/, coverage.out, /.forge/, /.worktrees/, settings.local.json, .DS_Store, .idea/, .vscode/.
- internal/assets/ does not exist.
- Local toolchains (06-context): Node v24.22.0, Python 3.14.6.
