# S60 findings (code today + specs this one depends on)

Code today (06-context.md conventions):
- internal/services/project_service.go:24 interface ProjectService; :31 unexported struct; :34 `currentTime func() time.Time`; :39 NewProjectService(…, currentTime, …) — copy for the clock seam.
- internal/repositories/project_repository.go:18 interface; :31 NewProjectRepository(fileStore storage.FileStore); :65 StorageLocation().
- internal/apperrors/project_errors.go:6-20 error struct + NewErr + Error/ExitCode/ErrorCode; :40-55 wrapping error with Unwrap.
- internal/apperrors/validation_errors.go:6,12 ErrInvalidInput / NewErrInvalidInput(field, reason) (exit 2).
- internal/apperrors/exit_codes.go:7-11 codes 0-4 (S02 adds 5-10); :16 ExitCodeFor.
- internal/storage/file_store.go:15-20 FileStore{ReadFile, WriteFile, FileExists, RootDirectory}; S02 R02/R04/R06 add AppendFile, ListFiles (non-recursive, root-relative, sorted, missing dir → empty), DeleteFile.
- internal/storage/local_file_store.go:23 NewLocalFileStore(rootDirectory) *LocalFileStore (atomic WriteFile).
- internal/testutil/testutil.go:17 FixedClock(); :22 DiscardLogger(); :34-43 FailingFileStore (ErrDiskFull).
- internal/cli/init_command.go:16 command shape (S02 changes it to take services.ProjectService).

Dependencies (their spec §4):
- S06 §4: models.Claim{SchemaVersion, ID, Facet, Claim, Level, Sources []ClaimSource{URL, Quote, Retrieved, Published, Primary}, Corroboration, Confidence, Status, AppliesTo, CheckedAt, Stale}; consts ClaimStatusVerified etc.; repositories.NewResearchRepository(fileStore) ResearchRepository; FindClaims: missing file → empty non-nil (S06 R05); corrupt line → ErrResearchFileCorrupt (S06 R06).
- S14 §4.1: models.Recipe (yaml tag order = RECIPE.md front matter order), RecipeService{ListRecipes, GetRecipe, MatchRecipe, PinRecipe}; repositories.NewLockRepository(projectFileStore) LockRepository{LockExists, FindLock, SaveLock}; ForgeLock.Recipes []LockedItem{ID, Version, Hash}; NewRecipeRepository(recipeFiles fs.FS, libraryDirectory) parses `---` front matter (S14 R02) and checks id == directory (R04), content rules §4.3; version shape ^v[0-9]+\.[0-9]+\.[0-9]+$; errors ErrRecipeNotFound(3), ErrRecipeInvalid(1), ErrLoadingRecipes(1), ErrLoadingLock(1), ErrLockInvalid(1).
- S14 §8/Q03: no project-local recipe overrides; library is embedded (read-only at run time).
- S02 R12-R14: unexported decodeYAMLStrict / encodeYAML in package repositories (2-space indent, strict known fields).
- S02 R15/R17: Config.ProjectDirectory (FORGE_PROJECT_DIR, default "."), App.ProjectFileStore.
- S19 §4: services.Prompter.Ask(models.Question) (models.Answer, error); models.QuestionKindSingleChoice, QuestionKindFreeText; QuestionOption{Value, Label, Description}; answer file key = question id or slot; missing entry → Default, no default → ErrAnswerMissing (2); EOF → ErrPromptInputClosed (10).
- S37 R27: command picks prompter: `--answers` → adapters.NewAnswerFilePrompter(path) else cli.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout()).
- internal/repositories/project_repository.go:15 unexported `projectStateFileName = "state.json"` (same package: reuse to test "is a Forge project").
- internal/config/config.go:15,31 DefaultForgeDirectory ".forge", Config.ForgeDirectory (FORGE_DIR).
