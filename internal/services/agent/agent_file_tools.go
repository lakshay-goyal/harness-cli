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

	defaultListDepth      = 3
	maxListDepth          = 8
	MaxListedEntries      = 200
	defaultGrepResults    = 50
	maxGrepResults        = 200
	maxGrepFileBytes      = 1 << 20
	binaryCheckBytes      = 8000
	MaxGrepLineCharacters = 200
	// maxGrepFilesSearched bounds how many files one grep_project call reads, so a search that matches nothing
	// cannot read a whole large tree.
	maxGrepFilesSearched = 5000

	defaultReadLineLimit   = 400
	maxReadLineLimit       = 2000
	maxLineWindowFileBytes = 4 << 20
	// lineWindowCharacterBudget keeps a line window under the toolbox's result cap, so the header's line range is
	// exactly what the model sees.
	lineWindowCharacterBudget = MaxToolResultLength - 1000
)

// Descriptions and JSON Schemas of the search tools, as the model sees them.
const (
	listProjectFilesDescription = "List files and folders inside the project to find where things are. Use it (and grep_project) before read_project_file, then read only the lines you need. Folders end with /. Skips .git, node_modules, vendor, dist, build, .venv, __pycache__ and secret files. path is a folder relative to the project (default: the whole project), pattern a glob on the file name such as *.ts, max_depth how many folder levels to go down (default 3, at most 8)."
	grepProjectDescription      = "Search the project's text files with a Go regular expression; returns matching lines as path:line: text. Use it (and list_project_files) before read_project_file to find where something is, then read only the lines around a match with read_project_file's offset and limit. Skips secret files, binary files, files over 1 MiB and the folders list_project_files skips. Narrow a search with path (a file or folder) and glob (a file-name glob such as *.go)."

	listProjectFilesSchema = `{"type":"object","properties":{"path":{"type":"string","description":"folder relative to the project folder; default: the whole project"},"pattern":{"type":"string","description":"glob matched against the file name, for example *.ts"},"max_depth":{"type":"integer","minimum":1,"maximum":8,"description":"how many folder levels to go down; default 3"}},"additionalProperties":false}`
	grepProjectSchema      = `{"type":"object","properties":{"pattern":{"type":"string","description":"Go regular expression (RE2 syntax)"},"path":{"type":"string","description":"file or folder relative to the project folder; default: the whole project"},"glob":{"type":"string","description":"glob matched against the file name, for example *.go"},"ignore_case":{"type":"boolean","description":"match without regard to upper and lower case"},"max_results":{"type":"integer","minimum":1,"maximum":200,"description":"most matching lines to return; default 50"}},"required":["pattern"],"additionalProperties":false}`
)

// ignoredDirectoryNames are folders list_project_files and grep_project never go into: tool caches, installed
// packages and build output, which are large and never what the agent is looking for.
var ignoredDirectoryNames = []string{".git", "node_modules", "vendor", "dist", "build", ".venv", "venv", "__pycache__",
	".next", ".nuxt", ".turbo", ".cache", "coverage", "target", ".terraform", ".gradle", ".idea", ".pytest_cache", ".mypy_cache"}

// The reasons the model sees when a number or a pattern it sent cannot be used.
var (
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
	if err := guardFileNameGlob(input.Pattern); err != nil {
		return nil, err
	}
	root, err := resolveSearchRoot(toolbox.settings.ProjectDirectory, input.Path)
	if err != nil {
		return nil, err
	}
	listing := &fileListing{root: root, pattern: input.Pattern, maxDepth: maxDepth}
	walkErr := filepath.WalkDir(root.startPath, func(path string, entry fs.DirEntry, err error) error {
		return listing.visit(ctx, path, entry, err)
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return listing.text(), nil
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
	if err := guardFileNameGlob(input.Glob); err != nil {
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
	search := &projectSearch{root: root, expression: expression, glob: input.Glob, maxResults: maxResults,
		maxFilesSearched: toolbox.maxGrepFilesSearched(), secretTexts: secretTexts}
	walkErr := filepath.WalkDir(root.startPath, func(path string, entry fs.DirEntry, err error) error {
		return search.visit(ctx, path, entry, err)
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return search.text(), nil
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

// guardFileNameGlob refuses a malformed file-name glob such as "[a-".
func guardFileNameGlob(glob string) error {
	if glob == "" {
		return nil
	}
	if _, err := filepath.Match(glob, "probe"); err != nil {
		return agenterrors.NewErrInvalidSearchPattern(glob, err)
	}
	return nil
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

// matchesFileNameGlob reports whether a file name matches the glob; an empty glob matches every name. The glob
// was checked by guardFileNameGlob, so Match cannot fail here.
func matchesFileNameGlob(glob string, fileName string) bool {
	if glob == "" {
		return true
	}
	matched, _ := filepath.Match(glob, fileName)
	return matched
}

// displayPath is a path relative to the project with forward slashes, the way the model names files.
func displayPath(projectPath string, path string) string {
	relativePath, err := filepath.Rel(projectPath, path)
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

// hideEnvValuesInRecord hides the .env values in the text of one of Forge's own files, such as the ledger of a
// simulation. Other files are the user's code and stay as they are. realPath has its links resolved.
func (toolbox *Toolbox) hideEnvValuesInRecord(realPath string, text string) (string, error) {
	realProject, err := filepath.EvalSymlinks(toolbox.settings.ProjectDirectory)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(filepath.Base(realPath), errUnreadableFile.Error())
	}
	if !isForgeRecord(displayPath(realProject, realPath)) {
		return text, nil
	}
	secretTexts, err := toolbox.envValuesToHide()
	if err != nil {
		return "", err
	}
	return build.RedactSecretValues(text, secretTexts), nil
}

// fileListing collects the entries of list_project_files while the walk runs.
type fileListing struct {
	root     searchRoot
	pattern  string
	maxDepth int
	entries  []string
	leftOut  int
}

// visit handles one entry of the walk. Symbolic links are listed but never followed, because WalkDir does not
// follow them.
func (listing *fileListing) visit(ctx context.Context, path string, entry fs.DirEntry, walkErr error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	if walkErr != nil {
		return walkFailure(listing.root, path)
	}
	if path == listing.root.startPath {
		listing.addFileStart(path, entry)
		return nil
	}
	if isHiddenFromSearch(entry) {
		return skipEntry(entry)
	}
	listing.add(path, entry)
	if entry.IsDir() && entryDepth(listing.root.startPath, path) >= listing.maxDepth {
		return filepath.SkipDir
	}
	return nil
}

// addFileStart lists the start path itself when it is a file, so listing a file shows that file.
func (listing *fileListing) addFileStart(path string, entry fs.DirEntry) {
	if !entry.IsDir() {
		listing.add(path, entry)
	}
}

// add keeps an entry that matches the pattern, or only counts it once the listing is full.
func (listing *fileListing) add(path string, entry fs.DirEntry) {
	if !matchesFileNameGlob(listing.pattern, entry.Name()) {
		return
	}
	if len(listing.entries) >= MaxListedEntries {
		listing.leftOut++
		return
	}
	shownPath := displayPath(listing.root.projectPath, path)
	if entry.IsDir() {
		shownPath += "/"
	}
	listing.entries = append(listing.entries, shownPath)
}

// text is what list_project_files returns: one path per line, then how many were left out.
func (listing *fileListing) text() string {
	if len(listing.entries) == 0 {
		return "no files match"
	}
	sort.Strings(listing.entries)
	text := strings.Join(listing.entries, "\n")
	if listing.leftOut > 0 {
		text += fmt.Sprintf("\n… %d more entries were left out; narrow path or pattern, or lower max_depth", listing.leftOut)
	}
	return text
}

// entryDepth is how many folder levels below the start path an entry is: 1 for a direct child.
func entryDepth(startPath string, path string) int {
	relativePath, err := filepath.Rel(startPath, path)
	if err != nil {
		return 1
	}
	return strings.Count(relativePath, string(filepath.Separator)) + 1
}

// maxGrepFilesSearched returns the file cap of one grep_project call.
func (toolbox *Toolbox) maxGrepFilesSearched() int {
	if toolbox.settings.MaxGrepFilesSearched > 0 {
		return toolbox.settings.MaxGrepFilesSearched
	}
	return maxGrepFilesSearched
}

// projectSearch collects the matches of grep_project while the walk runs.
type projectSearch struct {
	root       searchRoot
	expression *regexp.Regexp
	glob       string
	maxResults int
	matches    []string
	wasCut     bool
	// filesSearched counts the files read; the walk stops at maxFilesSearched and says so.
	filesSearched    int
	maxFilesSearched int
	reachedFileCap   bool
	secretTexts      []string // .env values, hidden in Forge's own records
}

// visit handles one entry of the walk and stops it once max_results matches are found.
func (search *projectSearch) visit(ctx context.Context, path string, entry fs.DirEntry, walkErr error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	if walkErr != nil {
		return walkFailure(search.root, path)
	}
	if path != search.root.startPath && isHiddenFromSearch(entry) {
		return skipEntry(entry)
	}
	if entry.IsDir() {
		return nil
	}
	if search.filesSearched >= search.maxFilesSearched {
		search.reachedFileCap = true
		return filepath.SkipAll
	}
	search.searchFile(path, entry)
	if search.wasCut {
		return filepath.SkipAll
	}
	return nil
}

// searchFile adds the matching lines of one file. Files that do not match the glob or cannot be searched are
// passed over without a word, like grep does.
func (search *projectSearch) searchFile(path string, entry fs.DirEntry) {
	if !matchesFileNameGlob(search.glob, entry.Name()) {
		return
	}
	content, isSearchable := readSearchableFile(path, entry)
	if !isSearchable {
		return
	}
	search.filesSearched++
	shownPath := displayPath(search.root.projectPath, path)
	text := string(content)
	if isForgeRecord(shownPath) {
		text = build.RedactSecretValues(text, search.secretTexts)
	}
	for index, line := range strings.Split(text, "\n") {
		if !search.expression.MatchString(line) {
			continue
		}
		if len(search.matches) >= search.maxResults {
			search.wasCut = true
			return
		}
		shownLine := cutToCharacters(strings.TrimSpace(line), MaxGrepLineCharacters)
		search.matches = append(search.matches, fmt.Sprintf("%s:%d: %s", shownPath, index+1, shownLine))
	}
}

// text is what grep_project returns: one match per line, then a note when the results were cut.
func (search *projectSearch) text() string {
	text := "no matches"
	if len(search.matches) > 0 {
		text = strings.Join(search.matches, "\n")
	}
	if search.wasCut {
		text += fmt.Sprintf("\n… results were cut at %d matches; narrow the search with path, glob or a more specific pattern", search.maxResults)
	}
	if search.reachedFileCap {
		text += fmt.Sprintf("\n… only the first %d files were searched; narrow the search with path or glob", search.maxFilesSearched)
	}
	return text
}

// readSearchableFile reads a file grep_project may search: a regular file (never a link, pipe or device) of at
// most maxGrepFileBytes that does not look binary.
func readSearchableFile(path string, entry fs.DirEntry) ([]byte, bool) {
	information, err := entry.Info()
	if err != nil || !information.Mode().IsRegular() || information.Size() > maxGrepFileBytes {
		return nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxGrepFileBytes))
	if err != nil || looksBinary(content) {
		return nil, false
	}
	return content, true
}

// looksBinary reports whether content has a NUL byte near its start, the way grep tells binary files apart.
func looksBinary(content []byte) bool {
	checkedBytes := content[:min(len(content), binaryCheckBytes)]
	return bytes.IndexByte(checkedBytes, 0) >= 0
}

// cutToCharacters shortens text to at most maxCharacters characters, never splitting a character in two.
func cutToCharacters(text string, maxCharacters int) string {
	characters := []rune(text)
	if len(characters) <= maxCharacters {
		return text
	}
	return string(characters[:maxCharacters]) + "…"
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

// readWholeFileOrFirstLines returns a small file exactly as it is, and the first line window of a long one.
func readWholeFileOrFirstLines(requestedPath string, absolutePath string) (string, error) {
	content, err := readRegularFileStart(absolutePath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, err.Error())
	}
	if len(content) <= lineWindowCharacterBudget && countLines(content) <= defaultReadLineLimit {
		return string(content), nil
	}
	return readLineWindow(requestedPath, absolutePath, 1, defaultReadLineLimit)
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

// readLineWindow reads lines offset to offset+limit-1 of a file, at most maxLineWindowFileBytes into it, and puts
// a header with the line range above them.
func readLineWindow(requestedPath string, absolutePath string, offset int, limit int) (string, error) {
	file, fileSize, err := openRegularFile(absolutePath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, err.Error())
	}
	defer file.Close()
	window := &lineWindow{firstLine: offset, limit: limit, fileIsCut: fileSize > maxLineWindowFileBytes}
	if err := window.collect(io.LimitReader(file, maxLineWindowFileBytes)); err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, errUnreadableFile.Error())
	}
	if offset > window.totalLines {
		reason := fmt.Sprintf("offset %d is past the end of the file, which has %d lines", offset, window.totalLines)
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, reason)
	}
	return window.text(), nil
}

// lineWindow collects the lines of read_project_file's window while the file is read.
type lineWindow struct {
	firstLine      int
	limit          int
	fileIsCut      bool
	lines          []string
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

// consider keeps the line just counted when it is inside the window and fits the character budget. The first
// line of the window is always kept, so even one very long line can be read.
func (window *lineWindow) consider(line string) {
	lineNumber := window.totalLines
	isInsideWindow := lineNumber >= window.firstLine && lineNumber < window.firstLine+window.limit
	if !isInsideWindow || window.budgetReached {
		return
	}
	if len(window.lines) > 0 && window.usedCharacters+len(line)+1 > lineWindowCharacterBudget {
		window.budgetReached = true
		return
	}
	window.lines = append(window.lines, line)
	window.usedCharacters += len(line) + 1
}

// text is the header with the line range, then the lines of the window.
func (window *lineWindow) text() string {
	lastLine := window.firstLine + len(window.lines) - 1
	header := fmt.Sprintf("lines %d-%d of %d", window.firstLine, lastLine, window.totalLines)
	if window.fileIsCut {
		header += " (the file is over 4 MiB; only lines in its first 4 MiB can be read)"
	}
	if lastLine < window.totalLines {
		header += " (use offset and limit to read more)"
	}
	return header + "\n" + strings.Join(window.lines, "\n")
}
