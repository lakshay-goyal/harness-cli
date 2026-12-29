package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/services/build"
	"harness_cli/internal/types"
)

// The file tools let the agent find things with list_project_files and grep_project, then read only the lines it
// needs with read_project_file. Their limits keep every result small, so the whole codebase never lands in the
// conversation.
const (
	listProjectFilesToolName = "list_project_files"
	grepProjectToolName      = "grep_project"
	readProjectFileToolName  = "read_project_file"

	// forgeRecordFolder starts the path of every file Forge writes about the project.
	forgeRecordFolder = ".forge/"
	// movedResultsFolder holds copies of earlier tool results, and savedChatsFolder this and earlier conversations. The
	// tools look into them only when path points there.
	movedResultsFolder = ".forge/context"
	savedChatsFolder   = ".forge/chats"

	defaultListDepth      = 3
	maxListDepth          = 8
	MaxListedEntries      = 200
	defaultGrepResults    = 50
	maxGrepResults        = 200
	binaryCheckBytes      = 8000
	MaxGrepLineCharacters = 200
	// maxGrepFilesSearched bounds how many files one grep_project call opens, so a search that matches nothing
	// cannot read a whole large tree.
	maxGrepFilesSearched = 5000
	// walkedEntriesPerSearchedFile bounds how many files and folders one listing or search looks at: this many for
	// every file a search may open, so a huge folder without a match ends too.
	walkedEntriesPerSearchedFile = 10

	// A search of a folder passes over files bigger than maxGrepFileMebibytes and names the first of them. A file that
	// path names is read up to maxScannedFileMebibytes, by grep_project and by read_project_file.
	bytesPerMebibyte        = 1 << 20
	maxGrepFileMebibytes    = 1
	maxScannedFileMebibytes = 32
	maxNamedTooBigFiles     = 3

	defaultReadLineLimit = 400
	maxReadLineLimit     = 2000
	// shownLinesByteBudget is how much of a result its lines may fill. The rest is for the header and the notes, so the
	// toolbox's result cap never cuts off what they say.
	shownLinesByteBudget = MaxToolResultLength - 1000
)

// Descriptions and JSON Schemas of the search tools, as the model sees them.
const (
	filePatternRule    = "A glob with a / matches the path relative to the searched folder (src/*.ts, **/*.ts for any folder); any other glob matches the file name (*.ts, *.{ts,go})."
	movedResultsRule   = "Files in .forge/context (tool results moved out of the conversation) are left out unless path points to that folder or to a file in it."
	skippedFolderNames = ".git, node_modules, vendor, dist, build, target, coverage, .venv, __pycache__ and tool caches"

	listProjectFilesDescription = "List files and folders inside the project to find where things are, top folders first and Forge's own .forge records last. Use it (and grep_project) before read_project_file, then read only the lines you need. Folders end with /. Skips " + skippedFolderNames + ", and secret files. path is a folder relative to the project (default: the whole project), pattern a glob, max_depth how many folder levels to go down (default 3, at most 8); the result says when deeper folders were left out. " + filePatternRule + " " + movedResultsRule
	grepProjectDescription      = "Search the project's text files with a Go regular expression; returns matching lines as path:line: text, the project's files first and Forge's own .forge records last. Of a long line you see the part around the match. Use it (and list_project_files) before read_project_file to find where something is, then read only the lines around a match with read_project_file's offset and limit. Skips secret files, binary files and " + skippedFolderNames + ". Files over 1 MiB are named but not searched; pass one as path to search its first 32 MiB. Narrow a search with path (a file or folder) and glob. " + filePatternRule + " " + movedResultsRule

	listProjectFilesSchema = `{"type":"object","properties":{"path":{"type":"string","description":"folder relative to the project folder; default: the whole project"},"pattern":{"type":"string","description":"glob: with a / it matches the path relative to the searched folder, for example src/**/*.ts; without one the file name, for example *.{ts,go}"},"max_depth":{"type":"integer","minimum":1,"maximum":8,"description":"how many folder levels to go down; default 3"}},"additionalProperties":false}`
	grepProjectSchema      = `{"type":"object","properties":{"pattern":{"type":"string","description":"Go regular expression (RE2 syntax)"},"path":{"type":"string","description":"file or folder relative to the project folder; default: the whole project"},"glob":{"type":"string","description":"glob: with a / it matches the path relative to the searched folder, for example src/**/*.ts; without one the file name, for example *.{ts,go}"},"ignore_case":{"type":"boolean","description":"match without regard to upper and lower case"},"max_results":{"type":"integer","minimum":1,"maximum":200,"description":"most matching lines to return; default 50"}},"required":["pattern"],"additionalProperties":false}`
)

// ignoredDirectoryNames are folders list_project_files and grep_project never go into: tool caches, installed
// packages and build output, which are large and never what the agent is looking for.
var ignoredDirectoryNames = []string{".git", "node_modules", "vendor", "dist", "build", ".venv", "venv", "__pycache__",
	".next", ".nuxt", ".turbo", ".cache", "coverage", "target", ".terraform", ".gradle", ".idea", ".pytest_cache", ".mypy_cache"}

// The reasons the model sees when a number, a pattern or a file it sent cannot be used.
var (
	errBinaryFile     = errors.New("it is a binary file")
	errNegativeNumber = errors.New("offset, limit, max_depth and max_results must not be negative")
	errBlankPattern   = errors.New("the pattern is blank")
)

// listProjectFilesArguments are the arguments of list_project_files.
type listProjectFilesArguments struct {
	Path     string `json:"path"`
	Pattern  string `json:"pattern"`
	MaxDepth int    `json:"max_depth"`
}

// ListProjectFiles lists the files and folders under a project folder, one relative path per line.
func (toolbox *Toolbox) ListProjectFiles(ctx context.Context, arguments json.RawMessage, _ types.Prompter) (any, error) {
	var input listProjectFilesArguments
	if err := decodeToolArguments(listProjectFilesToolName, arguments, &input); err != nil {
		return nil, err
	}
	maxDepth, err := boundedCount(listProjectFilesToolName, input.MaxDepth, defaultListDepth, maxListDepth)
	if err != nil {
		return nil, err
	}
	pattern, err := compileFilePattern(input.Pattern)
	if err != nil {
		return nil, err
	}
	root, err := resolveSearchRoot(toolbox.settings.ProjectDirectory, input.Path)
	if err != nil {
		return nil, err
	}
	listing := &fileListing{root: root, pattern: pattern, maxDepth: maxDepth}
	walk := &projectWalk{root: root, maxEntries: toolbox.maxWalkedEntries(), visit: listing.visit}
	if err := walk.run(ctx); err != nil {
		return nil, err
	}
	return listing.text() + walk.note(), nil
}

// grepProjectArguments are the arguments of grep_project.
type grepProjectArguments struct {
	Pattern    string `json:"pattern"`
	Path       string `json:"path"`
	Glob       string `json:"glob"`
	IgnoreCase bool   `json:"ignore_case"`
	MaxResults int    `json:"max_results"`
}

// GrepProject finds the lines of the project's text files that match a regular expression.
func (toolbox *Toolbox) GrepProject(ctx context.Context, arguments json.RawMessage, _ types.Prompter) (any, error) {
	var input grepProjectArguments
	if err := decodeToolArguments(grepProjectToolName, arguments, &input); err != nil {
		return nil, err
	}
	maxResults, err := boundedCount(grepProjectToolName, input.MaxResults, defaultGrepResults, maxGrepResults)
	if err != nil {
		return nil, err
	}
	expression, err := compileSearchPattern(input.Pattern, input.IgnoreCase)
	if err != nil {
		return nil, err
	}
	glob, err := compileFilePattern(input.Glob)
	if err != nil {
		return nil, err
	}
	root, err := resolveSearchRoot(toolbox.settings.ProjectDirectory, input.Path)
	if err != nil {
		return nil, err
	}
	secretTexts, err := toolbox.envValuesToHide()
	if err != nil {
		return nil, err
	}
	search := &projectSearch{root: root, expression: expression, glob: glob, maxResults: maxResults,
		maxFilesSearched: toolbox.maxGrepFilesSearched(), secretTexts: secretTexts}
	walk := &projectWalk{root: root, maxEntries: toolbox.maxWalkedEntries(), visit: search.visit}
	if err := walk.run(ctx); err != nil {
		return nil, err
	}
	return search.text() + walk.note(), nil
}

// boundedCount turns an optional count argument into a usable one: 0 means the default, more than the maximum
// means the maximum, and a negative number is refused.
func boundedCount(toolName string, value int, defaultValue int, maxValue int) (int, error) {
	if value < 0 {
		return 0, agenterrors.NewErrInvalidToolArguments(toolName, errNegativeNumber)
	}
	if value == 0 {
		return defaultValue, nil
	}
	return min(value, maxValue), nil
}

// compileSearchPattern compiles the model's regular expression, ignoring case when asked.
func compileSearchPattern(pattern string, ignoreCase bool) (*regexp.Regexp, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, agenterrors.NewErrInvalidSearchPattern(pattern, errBlankPattern)
	}
	source := pattern
	if ignoreCase {
		source = "(?i)" + pattern
	}
	expression, err := regexp.Compile(source)
	if err != nil {
		return nil, agenterrors.NewErrInvalidSearchPattern(pattern, err)
	}
	return expression, nil
}

// searchRoot is where a listing or a search starts. Both paths are real (symbolic links resolved), so a result's
// relative path is always inside the project.
type searchRoot struct {
	projectPath   string
	startPath     string
	requestedPath string
}

// resolveSearchRoot checks the folder or file a listing or search starts from. An empty path or "." means the
// whole project; any other path passes the same guards as read_project_file.
func resolveSearchRoot(projectDirectory string, requestedPath string) (searchRoot, error) {
	realProject, err := filepath.EvalSymlinks(projectDirectory)
	if err != nil {
		return searchRoot{}, agenterrors.NewErrProjectFileRefused(requestedPath, errUnreadableFile.Error())
	}
	if filepath.Clean(strings.TrimSpace(requestedPath)) == "." {
		return searchRoot{projectPath: realProject, startPath: realProject, requestedPath: "."}, nil
	}
	absolutePath, err := guardProjectFilePath(projectDirectory, requestedPath)
	if err != nil {
		return searchRoot{}, err
	}
	realPath, err := guardLinkTarget(projectDirectory, requestedPath, absolutePath)
	if err != nil {
		return searchRoot{}, err
	}
	return searchRoot{projectPath: realProject, startPath: realPath, requestedPath: requestedPath}, nil
}

// walkFailure is what a walk does when an entry cannot be read: a start path that cannot be read is refused, an
// unreadable folder below it is skipped. WalkDir reports read errors only for the start path and for folders.
func walkFailure(root searchRoot, path string) error {
	if path == root.startPath {
		return agenterrors.NewErrProjectFileRefused(root.requestedPath, errUnreadableFile.Error())
	}
	return filepath.SkipDir
}

// isHiddenFromSearch reports whether list and grep leave an entry out: an ignored folder or a secret file.
func isHiddenFromSearch(entry fs.DirEntry) bool {
	if entry.IsDir() {
		return isIgnoredDirectoryName(entry.Name())
	}
	return IsSecretFileName(entry.Name())
}

// isIgnoredDirectoryName reports whether a folder is one of ignoredDirectoryNames.
func isIgnoredDirectoryName(directoryName string) bool {
	for _, ignoredName := range ignoredDirectoryNames {
		if directoryName == ignoredName {
			return true
		}
	}
	return false
}

// skipEntry tells WalkDir to leave an entry out: SkipDir for a folder, nothing for a file.
func skipEntry(entry fs.DirEntry) error {
	if entry.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

// projectWalk walks the searched folder for list_project_files and grep_project. The person's files come first and
// Forge's own .forge folder last, so Forge's records never use up a limit before the person's files are reached.
type projectWalk struct {
	root         searchRoot
	maxEntries   int
	visit        func(ctx context.Context, path string, entry fs.DirEntry) error
	entriesSeen  int
	wasCut       bool     // the walk stopped at maxEntries
	forgeFolders []string // the .forge folder, once the walk met it; walked after everything else
}

// run walks the searched folder, starting with the start path itself.
func (walk *projectWalk) run(ctx context.Context) error {
	step := func(path string, entry fs.DirEntry, walkErr error) error {
		return walk.step(ctx, path, entry, walkErr)
	}
	if err := filepath.WalkDir(walk.root.startPath, step); err != nil {
		return err
	}
	for _, forgeFolder := range walk.forgeFolders {
		if err := filepath.WalkDir(forgeFolder, step); err != nil {
			return err
		}
	}
	return nil
}

// step handles one entry of the walk: it calls visit for every file and folder the tools may show.
func (walk *projectWalk) step(ctx context.Context, path string, entry fs.DirEntry, walkErr error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	if walkErr != nil {
		return walkFailure(walk.root, path)
	}
	if walk.mustLeaveOut(path, entry) {
		return skipEntry(entry)
	}
	if walk.entriesSeen >= walk.maxEntries {
		walk.wasCut = true
		return filepath.SkipAll
	}
	walk.entriesSeen++
	if err := walk.visit(ctx, path, entry); err != nil {
		return err
	}
	return walk.skipCopiesOfConversations(path, entry)
}

// mustLeaveOut reports whether the walk passes over an entry: one that is hidden from every search, or .forge the
// first time it is met, which is remembered for the end. What path points to is never left out.
func (walk *projectWalk) mustLeaveOut(path string, entry fs.DirEntry) bool {
	if path == walk.root.startPath {
		return false
	}
	if isHiddenFromSearch(entry) {
		return true
	}
	isForgeFolder := entry.IsDir() && strings.EqualFold(displayPath(walk.root.projectPath, path)+"/", forgeRecordFolder)
	if !isForgeFolder || containsText(walk.forgeFolders, path) {
		return false
	}
	walk.forgeFolders = append(walk.forgeFolders, path)
	return true
}

// skipCopiesOfConversations keeps the walk out of the folders with moved tool results and saved chats, unless path points
// to one: a search would find the words the agent just said.
func (walk *projectWalk) skipCopiesOfConversations(path string, entry fs.DirEntry) error {
	shownPath := displayPath(walk.root.projectPath, path)
	holdsCopies := strings.EqualFold(shownPath, movedResultsFolder) || strings.EqualFold(shownPath, savedChatsFolder)
	if entry.IsDir() && holdsCopies && path != walk.root.startPath {
		return filepath.SkipDir
	}
	return nil
}

// note says that the walk ended early, or nothing when it saw everything.
func (walk *projectWalk) note() string {
	if !walk.wasCut {
		return ""
	}
	return fmt.Sprintf("\n… only the first %d files and folders were looked at; pass a smaller folder as path", walk.maxEntries)
}

// displayPath is a path relative to a folder (usually the project) with forward slashes, the way the model names files.
func displayPath(folderPath string, path string) string {
	relativePath, err := filepath.Rel(folderPath, path)
	if err != nil {
		return filepath.Base(path)
	}
	return filepath.ToSlash(relativePath)
}

// isForgeRecord reports whether a path inside the project is one of Forge's own files. Case is ignored, because macOS
// opens .FORGE as .forge.
func isForgeRecord(shownPath string) bool {
	return strings.HasPrefix(strings.ToLower(shownPath), forgeRecordFolder)
}

// envValuesToHide returns the filled .env values, plain and as written inside JSON.
func (toolbox *Toolbox) envValuesToHide() ([]string, error) {
	if toolbox.dependencies.SecretEnvFileService == nil {
		return nil, nil
	}
	secretEnvironment, err := toolbox.dependencies.SecretEnvFileService.SecretEnvironment()
	if err != nil {
		return nil, err
	}
	return build.SecretTextsInJSON(secretEnvironment.SecretValues), nil
}

// envValuesToHideIn returns the .env values to hide in one file: all of them in one of Forge's own files, such as the
// ledger of a simulation, and none in any other file, which is the user's code. realPath has its links resolved.
func (toolbox *Toolbox) envValuesToHideIn(realPath string) ([]string, error) {
	realProject, err := filepath.EvalSymlinks(toolbox.settings.ProjectDirectory)
	if err != nil {
		return nil, agenterrors.NewErrProjectFileRefused(filepath.Base(realPath), errUnreadableFile.Error())
	}
	if !isForgeRecord(displayPath(realProject, realPath)) {
		return nil, nil
	}
	return toolbox.envValuesToHide()
}

// fileListing collects the entries of list_project_files while the walk runs.
type fileListing struct {
	root       searchRoot
	pattern    filePattern
	maxDepth   int
	entries    []string
	wasTooDeep bool // a folder was not entered because of maxDepth
}

// visit handles one entry of the walk. Symbolic links are listed but never followed, because WalkDir does not
// follow them.
func (listing *fileListing) visit(_ context.Context, path string, entry fs.DirEntry) error {
	if path == listing.root.startPath {
		// The start path is only listed when it is a file, so listing a file shows that file, whatever the pattern.
		if !entry.IsDir() {
			listing.entries = append(listing.entries, displayPath(listing.root.projectPath, path))
		}
		return nil
	}
	pathBelowStart := displayPath(listing.root.startPath, path)
	if listing.pattern.matches(pathBelowStart) {
		listing.add(path, entry)
	}
	if entry.IsDir() && folderDepth(pathBelowStart) >= listing.maxDepth-1 {
		listing.wasTooDeep = true
		return filepath.SkipDir
	}
	return nil
}

// add keeps an entry the way the model names it: relative to the project, a folder with a slash at its end.
func (listing *fileListing) add(path string, entry fs.DirEntry) {
	shownPath := displayPath(listing.root.projectPath, path)
	if entry.IsDir() {
		shownPath += "/"
	}
	listing.entries = append(listing.entries, shownPath)
}

// text is what list_project_files returns: one path per line, then what was left out.
func (listing *fileListing) text() string {
	if len(listing.entries) == 0 {
		return "no files match" + listing.tooDeepNote()
	}
	sort.Slice(listing.entries, func(first int, second int) bool {
		return isListedBefore(listing.entries[first], listing.entries[second])
	})
	shownEntries := linesThatFit(listing.entries[:min(len(listing.entries), MaxListedEntries)], shownLinesByteBudget)
	text := strings.Join(shownEntries, "\n")
	if leftOut := len(listing.entries) - len(shownEntries); leftOut > 0 {
		text += fmt.Sprintf("\n… %d more entries were left out; narrow path or pattern, or lower max_depth", leftOut)
	}
	return text + listing.tooDeepNote()
}

// tooDeepNote says that deeper folders were not listed, or is empty when all were.
func (listing *fileListing) tooDeepNote() string {
	if !listing.wasTooDeep {
		return ""
	}
	return fmt.Sprintf("\n… folders deeper than %d levels were not listed; raise max_depth (at most %d) or pass a deeper folder as path", listing.maxDepth, maxListDepth)
}

// linesThatFit returns the first lines that together, with a newline after each, fill at most byteBudget bytes.
func linesThatFit(lines []string, byteBudget int) []string {
	usedBytes := 0
	for index, line := range lines {
		usedBytes += len(line) + 1
		if usedBytes > byteBudget {
			return lines[:index]
		}
	}
	return lines
}

// isListedBefore orders a listing: Forge's own records last, then the top folders first, then by name. A long listing
// is cut at its end, so the overview is what stays.
func isListedBefore(first string, second string) bool {
	if isForgeRecord(first) != isForgeRecord(second) {
		return isForgeRecord(second)
	}
	if folderDepth(first) != folderDepth(second) {
		return folderDepth(first) < folderDepth(second)
	}
	return first < second
}

// folderDepth is how many folders a path goes through: 0 for readme.md and src/, 1 for src/main.go.
func folderDepth(shownPath string) int {
	return strings.Count(strings.TrimSuffix(shownPath, "/"), "/")
}

// maxGrepFilesSearched returns the file cap of one grep_project call.
func (toolbox *Toolbox) maxGrepFilesSearched() int {
	if toolbox.settings.MaxGrepFilesSearched > 0 {
		return toolbox.settings.MaxGrepFilesSearched
	}
	return maxGrepFilesSearched
}

// maxWalkedEntries returns how many files and folders one listing or search looks at.
func (toolbox *Toolbox) maxWalkedEntries() int {
	return toolbox.maxGrepFilesSearched() * walkedEntriesPerSearchedFile
}

// projectSearch collects the matches of grep_project while the walk runs.
type projectSearch struct {
	root       searchRoot
	expression *regexp.Regexp
	glob       filePattern
	maxResults int
	matches    []string
	wasCut     bool
	// filesSearched counts the files opened, binary ones too; the walk stops at maxFilesSearched and says so.
	filesSearched    int
	maxFilesSearched int
	reachedFileCap   bool
	tooBigCount      int
	tooBigNames      []string // the first maxNamedTooBigFiles of them
	namedFileIsCut   bool     // the file that path names is longer than what is read of it
	secretTexts      []string // .env values, hidden in Forge's own records
}

// visit handles one entry of the walk and stops the walk at the match limit or the file limit. A binary or unreadable
// file is passed over like grep does, unless path names it: then "no matches" would be false, so it is refused.
func (search *projectSearch) visit(ctx context.Context, path string, entry fs.DirEntry) error {
	if entry.IsDir() {
		return nil
	}
	isNamedFile := path == search.root.startPath
	if !isNamedFile && !search.glob.matches(displayPath(search.root.startPath, path)) {
		return nil
	}
	if search.filesSearched >= search.maxFilesSearched {
		search.reachedFileCap = true
		return filepath.SkipAll
	}
	err := search.searchFile(ctx, path, isNamedFile)
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	if err != nil && isNamedFile {
		return agenterrors.NewErrProjectFileRefused(search.root.requestedPath, err.Error())
	}
	if search.wasCut {
		return filepath.SkipAll
	}
	return nil
}

// searchFile adds the matching lines of one file. A big file is only searched when path names it, and else counted.
func (search *projectSearch) searchFile(ctx context.Context, path string, isNamedFile bool) error {
	search.filesSearched++
	file, fileSize, err := openTextFile(path)
	if err != nil {
		return err
	}
	defer file.Close()
	shownPath := displayPath(search.root.projectPath, path)
	if !isNamedFile && fileSize > maxGrepFileMebibytes*bytesPerMebibyte {
		search.rememberTooBig(shownPath)
		return nil
	}
	search.namedFileIsCut = isLongerThanScanned(fileSize)
	secretTexts := []string{}
	if isForgeRecord(shownPath) {
		secretTexts = search.secretTexts
	}
	text, err := textWithoutSecrets(file, secretTexts)
	if err != nil {
		return err
	}
	return search.searchLines(ctx, shownPath, bufio.NewReader(text))
}

// rememberTooBig counts a file that was not searched because of its size, and keeps the first names.
func (search *projectSearch) rememberTooBig(shownPath string) {
	search.tooBigCount++
	if len(search.tooBigNames) < maxNamedTooBigFiles {
		search.tooBigNames = append(search.tooBigNames, shownPath)
	}
}

// searchLines adds the matching lines of a text, until max_results matches are found.
func (search *projectSearch) searchLines(ctx context.Context, shownPath string, text *bufio.Reader) error {
	for lineNumber := 1; ctx.Err() == nil; lineNumber++ {
		line, err := text.ReadString('\n')
		isLastLine := errors.Is(err, io.EOF)
		if err != nil && !isLastLine {
			return errUnreadableFile
		}
		if isLastLine && line == "" {
			return nil
		}
		search.addMatch(shownPath, lineNumber, strings.TrimSuffix(line, "\n"))
		if isLastLine || search.wasCut {
			return nil
		}
	}
	return ctx.Err()
}

// addMatch keeps a line that matches, or notes that the search was cut once max_results lines are kept.
func (search *projectSearch) addMatch(shownPath string, lineNumber int, line string) {
	match := search.expression.FindStringIndex(line)
	if match == nil {
		return
	}
	if len(search.matches) >= search.maxResults {
		search.wasCut = true
		return
	}
	search.matches = append(search.matches, fmt.Sprintf("%s:%d: %s", shownPath, lineNumber, partAroundMatch(line, match[0], match[1])))
}

// partAroundMatch is a short line without the spaces around it, or MaxGrepLineCharacters characters of a long one with
// the match in the middle and … on each side that was cut. The match runs from byte matchStart to byte matchEnd.
func partAroundMatch(line string, matchStart int, matchEnd int) string {
	trimmedLine := strings.TrimSpace(line)
	if utf8.RuneCountInString(trimmedLine) <= MaxGrepLineCharacters {
		return trimmedLine
	}
	characters := []rune(line)
	charactersBefore := utf8.RuneCountInString(line[:matchStart])
	matchLength := utf8.RuneCountInString(line[matchStart:matchEnd])
	partStart := max(0, charactersBefore-max(0, MaxGrepLineCharacters-matchLength)/2)
	partEnd := min(len(characters), partStart+MaxGrepLineCharacters)
	partStart = max(0, partEnd-MaxGrepLineCharacters)
	part := strings.TrimSpace(string(characters[partStart:partEnd]))
	if partStart > 0 {
		part = "…" + part
	}
	if partEnd < len(characters) {
		part += "…"
	}
	return part
}

// text is what grep_project returns: one match per line, then a note for everything that was not searched.
func (search *projectSearch) text() string {
	notes := search.notSearchedNotes()
	if len(search.matches) == 0 {
		return "no matches" + notes
	}
	// The notes name files, whose paths can be long, so the matches make room for them.
	shownMatches := linesThatFit(search.matches, shownLinesByteBudget-len(notes))
	text := strings.Join(shownMatches, "\n")
	if search.wasCut || len(shownMatches) < len(search.matches) {
		text += fmt.Sprintf("\n… results were cut at %d matches; narrow the search with path, glob or a more specific pattern", len(shownMatches))
	}
	return text + notes
}

// notSearchedNotes says which files were not searched, or not to their end. It is empty when all were.
func (search *projectSearch) notSearchedNotes() string {
	notes := ""
	if search.reachedFileCap {
		notes += fmt.Sprintf("\n… only the first %d files were searched; narrow the search with path or glob", search.maxFilesSearched)
	}
	if search.namedFileIsCut {
		notes += fmt.Sprintf("\n… only the first %d MiB of %s were searched", maxScannedFileMebibytes, search.root.requestedPath)
	}
	return notes + search.tooBigNote()
}

// tooBigNote names the files that were not searched because of their size, or is empty without any.
func (search *projectSearch) tooBigNote() string {
	names := strings.Join(search.tooBigNames, ", ")
	if unnamedCount := search.tooBigCount - len(search.tooBigNames); unnamedCount > 0 {
		names += fmt.Sprintf(" and %d more", unnamedCount)
	}
	switch search.tooBigCount {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("\n… 1 file over %d MiB was not searched: %s; pass it as path to search it", maxGrepFileMebibytes, names)
	default:
		return fmt.Sprintf("\n… %d files over %d MiB were not searched: %s; pass one as path to search it", search.tooBigCount, maxGrepFileMebibytes, names)
	}
}

// openTextFile opens a regular file (never a pipe or device) that does not look binary, and returns its size.
func openTextFile(absolutePath string) (*os.File, int64, error) {
	file, fileSize, err := openRegularFile(absolutePath)
	if err != nil {
		return nil, 0, err
	}
	if err := guardNotBinary(file); err != nil {
		return nil, 0, errors.Join(err, file.Close())
	}
	return file, fileSize, nil
}

// guardNotBinary refuses a file with a NUL byte near its start, the way grep tells binary files apart. ReadAt leaves
// the file at its start for the caller.
func guardNotBinary(file *os.File) error {
	start := make([]byte, binaryCheckBytes)
	byteCount, err := file.ReadAt(start, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return errUnreadableFile
	}
	if bytes.IndexByte(start[:byteCount], 0) >= 0 {
		return errBinaryFile
	}
	return nil
}

// isLongerThanScanned reports whether the tools can only read the start of a file of this size.
func isLongerThanScanned(fileSize int64) bool {
	return fileSize > maxScannedFileMebibytes*bytesPerMebibyte
}

// textWithoutSecrets is the text of a file that a tool may show, at most its first 32 MiB. The secrets are hidden in
// the whole text at once, before any line is matched or cut, so no cut can leave a piece of one.
func textWithoutSecrets(file io.Reader, secretTexts []string) (io.Reader, error) {
	text := io.LimitReader(file, maxScannedFileMebibytes*bytesPerMebibyte)
	if len(secretTexts) == 0 {
		return text, nil
	}
	content, err := io.ReadAll(text)
	if err != nil {
		return nil, errUnreadableFile
	}
	return strings.NewReader(build.HideSecrets(string(content), secretTexts)), nil
}

// boundedLineWindow turns read_project_file's offset and limit into a usable window: offset counts from 1 and
// defaults to 1, limit defaults to defaultReadLineLimit and never exceeds maxReadLineLimit.
func boundedLineWindow(offset int, limit int) (int, int, error) {
	if offset < 0 {
		return 0, 0, agenterrors.NewErrInvalidToolArguments(readProjectFileToolName, errNegativeNumber)
	}
	boundedLimit, err := boundedCount(readProjectFileToolName, limit, defaultReadLineLimit, maxReadLineLimit)
	if err != nil {
		return 0, 0, err
	}
	return max(offset, 1), boundedLimit, nil
}

// projectTextFile is a file that read_project_file may read: its path was checked and its links are resolved.
type projectTextFile struct {
	requestedPath string // as the model wrote it, for errors
	realPath      string
	secretTexts   []string // .env values to hide in it
}

// readWholeFileOrFirstLines returns a small file exactly as it is, and the first line window of a long one.
func readWholeFileOrFirstLines(textFile projectTextFile) (string, error) {
	content, err := readTextFileStart(textFile.realPath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(textFile.requestedPath, err.Error())
	}
	if len(content) <= shownLinesByteBudget && countLines(content) <= defaultReadLineLimit {
		return build.HideSecrets(string(content), textFile.secretTexts), nil
	}
	return readLineWindow(textFile, 1, defaultReadLineLimit)
}

// countLines counts the lines of content; a last line without a newline still counts.
func countLines(content []byte) int {
	if len(content) == 0 {
		return 0
	}
	lineCount := bytes.Count(content, []byte("\n"))
	if content[len(content)-1] != '\n' {
		lineCount++
	}
	return lineCount
}

// readLineWindow reads lines offset to offset+limit-1 of a file and puts a header with the line range above them.
func readLineWindow(textFile projectTextFile, offset int, limit int) (string, error) {
	file, fileSize, err := openTextFile(textFile.realPath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(textFile.requestedPath, err.Error())
	}
	defer file.Close()
	text, err := textWithoutSecrets(file, textFile.secretTexts)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(textFile.requestedPath, err.Error())
	}
	window := &lineWindow{firstLine: offset, limit: limit, fileIsCut: isLongerThanScanned(fileSize)}
	if err := window.collect(text); err != nil {
		return "", agenterrors.NewErrProjectFileRefused(textFile.requestedPath, errUnreadableFile.Error())
	}
	if offset > window.totalLines {
		return "", agenterrors.NewErrProjectFileRefused(textFile.requestedPath, window.pastTheEndReason())
	}
	return window.text(), nil
}

// lineWindow collects the lines of read_project_file's window while the file is read.
type lineWindow struct {
	firstLine      int
	limit          int
	fileIsCut      bool // only the start of the file is read, so totalLines is not the whole file
	lines          []string
	longLineNote   string // set when one line was too long to show whole
	usedCharacters int
	totalLines     int
	budgetReached  bool
}

// collect reads every line, counting them all and keeping those inside the window.
func (window *lineWindow) collect(reader io.Reader) error {
	bufferedReader := bufio.NewReader(reader)
	for {
		line, err := bufferedReader.ReadString('\n')
		if line != "" {
			window.totalLines++
			window.consider(strings.TrimSuffix(line, "\n"))
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// consider keeps the line just counted when it is inside the window and fits the character budget. Of a first line
// that is longer than the whole budget the start is kept, so even such a line can be looked at.
func (window *lineWindow) consider(line string) {
	lineNumber := window.totalLines
	isInsideWindow := lineNumber >= window.firstLine && lineNumber < window.firstLine+window.limit
	if !isInsideWindow || window.budgetReached {
		return
	}
	if window.usedCharacters+len(line) <= shownLinesByteBudget {
		window.lines = append(window.lines, line)
		window.usedCharacters += len(line) + 1
		return
	}
	window.budgetReached = true
	if len(window.lines) == 0 {
		window.keepStartOfLongLine(line)
	}
}

// keepStartOfLongLine keeps what fits of a line, cut between two characters, and notes how long the line is.
func (window *lineWindow) keepStartOfLongLine(line string) {
	shownStart := cutText(line, shownLinesByteBudget, "")
	window.lines = append(window.lines, shownStart)
	window.longLineNote = fmt.Sprintf("\n… line %d has %d characters and only its first %d are shown; search it with grep_project",
		window.firstLine, utf8.RuneCountInString(line), utf8.RuneCountInString(shownStart))
}

// text is the header with the line range, then the lines of the window and a note about a line that was cut.
func (window *lineWindow) text() string {
	lastLine := window.firstLine + len(window.lines) - 1
	header := fmt.Sprintf("lines %d-%d of %d", window.firstLine, lastLine, window.totalLines)
	if window.fileIsCut {
		header += fmt.Sprintf(" (the file goes on: only its first %d MiB can be read, and those have %d lines)", maxScannedFileMebibytes, window.totalLines)
	}
	longLineNote := window.longLineNote
	if lastLine < window.totalLines {
		header += " (use offset and limit to read more)"
		if longLineNote != "" {
			longLineNote += fmt.Sprintf(", or use offset=%d to read on", lastLine+1)
		}
	}
	return header + "\n" + strings.Join(window.lines, "\n") + longLineNote
}

// pastTheEndReason says why nothing is at the window's first line: how many lines the file, or the part of it that can
// be read, has.
func (window *lineWindow) pastTheEndReason() string {
	if window.fileIsCut {
		return fmt.Sprintf("offset %d is past the part that can be read: the first %d MiB have %d lines", window.firstLine, maxScannedFileMebibytes, window.totalLines)
	}
	return fmt.Sprintf("offset %d is past the end of the file, which has %d lines", window.firstLine, window.totalLines)
}
