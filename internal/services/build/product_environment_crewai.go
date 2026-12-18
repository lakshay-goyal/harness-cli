package build

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// crewaiSiteRoots are the package folders an environment can have: the standard venv layout for each supported
// Python, and the flat packages folder the e2e fake installer makes.
func crewaiSiteRoots(framework string) []string {
	environment := compiletarget.PythonEnvironmentDirectoryOf(framework)
	return []string{
		environment + "/packages",
		environment + "/lib/python3.11/site-packages",
		environment + "/lib/python3.12/site-packages",
		environment + "/lib/python3.13/site-packages",
		environment + "/Lib/site-packages",
	}
}

// installedCrewAIPackage is one distribution found by its .dist-info folder.
type installedCrewAIPackage struct {
	distDirectory string // folder name, such as crewai-1.15.52.dist-info
	version       string
}

// checkCrewAIEnvironment answers the CrewAI readiness question from files only, without starting Python. It checks
// the pinned package versions and module folders, each required distribution, and the packages an AI step loads late.
func (service *productEnvironmentService) checkCrewAIEnvironment(run productEnvironmentRun) (pythonStart, error) {
	version, versionProblem, err := service.checkCrewAIPythonVersion(run)
	if err != nil {
		return pythonStart{}, err
	}
	if versionProblem != "" {
		return pythonStart{version: version, reason: versionProblem}, nil
	}
	siteRoot, packages, err := service.crewAIPackages(run)
	if err != nil {
		return pythonStart{}, err
	}
	warning, reason, err := service.checkCrewAIRequiredPackages(run, siteRoot, packages)
	if err != nil {
		return pythonStart{}, err
	}
	if reason != "" {
		return pythonStart{reason: reason}, nil
	}
	return pythonStart{version: version, warning: warning}, nil
}

// checkCrewAIRequiredPackages checks every pinned package and returns the notice warning and first reason.
func (service *productEnvironmentService) checkCrewAIRequiredPackages(run productEnvironmentRun, siteRoot string, packages map[string]installedCrewAIPackage) (string, string, error) {
	warning := ""
	for _, packageLine := range run.packages {
		lineWarning, reason, err := service.checkCrewAIOnePackageLine(run, siteRoot, packages, packageLine)
		if err != nil {
			return "", "", err
		}
		if lineWarning != "" {
			warning = lineWarning
		}
		if reason != "" {
			return warning, reason, nil
		}
	}
	return warning, "", nil
}

// checkCrewAIOnePackageLine checks one package line, either as a notice-only connector or as a required package.
func (service *productEnvironmentService) checkCrewAIOnePackageLine(run productEnvironmentRun, siteRoot string, packages map[string]installedCrewAIPackage, packageLine string) (string, string, error) {
	packageVersion, err := compiletarget.VersionOfPackage(packageLine)
	if err != nil {
		return "", "", err
	}
	if crewAIPackageIsNoticeOnly(run, packageVersion) {
		return service.checkCrewAINoticeOnlyPackage(run, siteRoot, packages, packageLine, packageVersion)
	}
	reason, problemErr := service.checkCrewAIOnePackage(run, siteRoot, packages, packageLine, packageVersion)
	return "", reason, problemErr
}

// crewAIPackageIsNoticeOnly says whether a connector package matters only for a failed run's notice.
func crewAIPackageIsNoticeOnly(run productEnvironmentRun, packageVersion types.FrameworkVersion) bool {
	return run.isDeployed && compiletarget.IsConnectorPackage(packageVersion) && !run.needs.nodesUseConnectors
}

// checkCrewAINoticeOnlyPackage checks a connector package that only the failure notice needs.
func (service *productEnvironmentService) checkCrewAINoticeOnlyPackage(run productEnvironmentRun, siteRoot string, packages map[string]installedCrewAIPackage, packageLine string, packageVersion types.FrameworkVersion) (string, string, error) {
	if !run.needs.usesConnectors {
		return "", "", nil // nothing of this product starts an MCP server
	}
	problem, problemErr := service.checkCrewAIPackage(siteRoot, packages, packageLine, packageVersion)
	if problemErr != nil || problem == "" {
		return "", "", problemErr
	}
	return problem + pythonNoticeFailsEnd, "", nil
}

// checkCrewAIOnePackage checks one required package and its late-loaded packages.
func (service *productEnvironmentService) checkCrewAIOnePackage(run productEnvironmentRun, siteRoot string, packages map[string]installedCrewAIPackage, packageLine string, packageVersion types.FrameworkVersion) (string, error) {
	problem, problemErr := service.checkCrewAIPackage(siteRoot, packages, packageLine, packageVersion)
	if problemErr != nil || problem != "" {
		return problem, problemErr
	}
	if !run.needs.callsAModel {
		return "", nil
	}
	return service.checkCrewAILatePackages(siteRoot, packages, packageVersion)
}

// checkCrewAILatePackages checks the packages an AI step loads only at run time.
func (service *productEnvironmentService) checkCrewAILatePackages(siteRoot string, packages map[string]installedCrewAIPackage, packageVersion types.FrameworkVersion) (string, error) {
	for _, latePackage := range packageVersion.LatePackages {
		lateProblem, lateErr := service.checkCrewAILatePackage(siteRoot, packages, latePackage, map[string]bool{})
		if lateErr != nil || lateProblem != "" {
			return lateProblem, lateErr
		}
	}
	return "", nil
}

// checkCrewAIPythonVersion reads the environment's pyvenv.cfg and checks its version against the framework range.
func (service *productEnvironmentService) checkCrewAIPythonVersion(run productEnvironmentRun) (pythonVersion, string, error) {
	allowedRange, err := pythonRangeOf(run.framework)
	if err != nil {
		return pythonVersion{}, "", err
	}
	configPath := compiletarget.PythonEnvironmentDirectoryOf(run.framework) + "/pyvenv.cfg"
	content, err := service.dependencies.ProjectStore.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return pythonVersion{}, configPath + " is missing, so the Python version is not known", nil
	}
	if err != nil {
		return pythonVersion{}, "", err
	}
	version, ok := parsePyvenvPythonVersion(string(content))
	if !ok {
		return pythonVersion{}, configPath + " has no Python version", nil
	}
	if !allowedRange.contains(version) {
		return version, run.programPath + " is Python " + version.text + "; " + run.framework + " needs Python " + allowedRange.describe(), nil
	}
	return version, "", nil
}

// parsePyvenvPythonVersion reads the version or version_info value of pyvenv.cfg.
func parsePyvenvPythonVersion(content string) (pythonVersion, bool) {
	values := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "version" || key == "version_info" {
			values[key] = strings.TrimSpace(value)
		}
	}
	for _, key := range []string{"version", "version_info"} {
		text, found := values[key]
		if !found {
			continue
		}
		parts := strings.Split(text, ".")
		if len(parts) > 3 {
			parts = parts[:3]
		}
		if version, ok := parsePythonVersion("Python " + strings.Join(parts, ".")); ok {
			return version, true
		}
	}
	return pythonVersion{}, false
}

// crewAIPackages picks the package folder of the environment and maps every installed distribution name to its dir.
func (service *productEnvironmentService) crewAIPackages(run productEnvironmentRun) (string, map[string]installedCrewAIPackage, error) {
	for _, siteRoot := range crewaiSiteRoots(run.framework) {
		directories, err := service.listDirectories(siteRoot)
		if err != nil {
			return "", nil, err
		}
		packages := map[string]installedCrewAIPackage{}
		for _, directory := range directories {
			folder := path.Base(directory)
			if !strings.HasSuffix(folder, ".dist-info") {
				continue
			}
			name, version, ok := splitDistributionFolder(folder)
			if !ok {
				continue
			}
			packages[name] = installedCrewAIPackage{distDirectory: folder, version: version}
		}
		if len(packages) > 0 {
			return siteRoot, packages, nil
		}
	}
	return crewaiSiteRoots(run.framework)[0], map[string]installedCrewAIPackage{}, nil
}

// listDirectories returns the direct folders of relativeDirectory, or an empty list when the store cannot list them.
func (service *productEnvironmentService) listDirectories(relativeDirectory string) ([]string, error) {
	lister, canList := service.dependencies.ProjectStore.(types.DirectoryListingFileStore)
	if !canList {
		return nil, nil
	}
	directories, err := lister.ListDirectories(relativeDirectory)
	if err != nil {
		return nil, err
	}
	return directories, nil
}

// splitDistributionFolder turns "crewai-1.15.52.dist-info" into its normalized name and version.
func splitDistributionFolder(folder string) (string, string, bool) {
	stem := strings.TrimSuffix(folder, ".dist-info")
	separator := strings.Index(stem, "-")
	if separator <= 0 || separator == len(stem)-1 {
		return "", "", false
	}
	return normalizeDistributionName(stem[:separator]), stem[separator+1:], true
}

// normalizeDistributionName turns package spellings such as "typing-extensions", "typing_extensions" and
// "typing.extensions" into one key.
func normalizeDistributionName(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	normalized = strings.NewReplacer("_", "-", ".", "-").Replace(normalized)
	for strings.Contains(normalized, "--") {
		normalized = strings.ReplaceAll(normalized, "--", "-")
	}
	return normalized
}

// checkCrewAIPackage checks one pinned package line: version, module folder, and every required distribution.
func (service *productEnvironmentService) checkCrewAIPackage(siteRoot string, packages map[string]installedCrewAIPackage, packageLine string, packageVersion types.FrameworkVersion) (string, error) {
	packageName := compiletarget.NameOfPackage(packageLine)
	wantedVersion := strings.TrimPrefix(packageLine, packageName+"==")
	installed, found := packages[normalizeDistributionName(packageName)]
	if !found {
		return packageName + " is not installed", nil
	}
	if installed.version != wantedVersion {
		return packageName + " is installed as " + installed.version + ", not " + wantedVersion, nil
	}
	if packageVersion.Module != "" {
		exists, err := service.moduleExists(siteRoot, packageVersion.Module)
		if err != nil {
			return "", err
		}
		if !exists {
			return packageName + " cannot be imported: ModuleNotFoundError: No module named '" + packageVersion.Module + "'", nil
		}
	}
	return service.checkCrewAIDistributionTree(siteRoot, packages, installed, map[string]bool{})
}

// checkCrewAIDistributionTree walks the unconditional Requires-Dist entries of one distribution, checking that every
// distribution in the chain has its RECORD files (or its module folder when there is no RECORD).
func (service *productEnvironmentService) checkCrewAIDistributionTree(siteRoot string, packages map[string]installedCrewAIPackage, installed installedCrewAIPackage, seen map[string]bool) (string, error) {
	name, _, ok := splitDistributionFolder(installed.distDirectory)
	if !ok {
		return "", nil
	}
	if seen[name] {
		return "", nil
	}
	seen[name] = true
	complete, err := service.distributionComplete(siteRoot, installed)
	if err != nil {
		return "", err
	}
	if !complete {
		return name + " is not complete", nil
	}
	requires, err := service.readRequiresDist(siteRoot, installed.distDirectory)
	if err != nil {
		return "", err
	}
	for _, requirement := range requires {
		dependency, found := packages[normalizeDistributionName(requirement)]
		if !found {
			return requirement + " is not installed", nil
		}
		problem, dependencyErr := service.checkCrewAIDistributionTree(siteRoot, packages, dependency, seen)
		if dependencyErr != nil || problem != "" {
			return problem, dependencyErr
		}
	}
	return "", nil
}

// crewAIDistributionModules maps distribution names whose import name differs from the folder-derived name.
var crewAIDistributionModules = map[string]string{
	"beautifulsoup4":         "bs4",
	"opencv-python":          "cv2",
	"opencv-python-headless": "cv2",
	"pillow":                 "PIL",
	"protobuf":               "google",
	"pymupdf":                "fitz",
	"python-dateutil":        "dateutil",
	"python-docx":            "docx",
	"python-pptx":            "pptx",
	"pyyaml":                 "yaml",
	"scikit-learn":           "sklearn",
}

// distributionComplete checks the RECORD files of a required distribution, or its module folder when it has no RECORD.
func (service *productEnvironmentService) distributionComplete(siteRoot string, installed installedCrewAIPackage) (bool, error) {
	_, recordErr := service.dependencies.ProjectStore.ReadFile(siteRoot + "/" + installed.distDirectory + "/RECORD")
	if !errors.Is(recordErr, fs.ErrNotExist) && recordErr != nil {
		return false, recordErr
	}
	if errors.Is(recordErr, fs.ErrNotExist) {
		return service.distributionModulesExist(siteRoot, installed.distDirectory)
	}
	return service.distributionFilesExist(siteRoot, installed.distDirectory)
}

// distributionModulesExist checks the modules named in top_level.txt, or the known real module name of the distribution.
func (service *productEnvironmentService) distributionModulesExist(siteRoot string, distDirectory string) (bool, error) {
	name, _, ok := splitDistributionFolder(distDirectory)
	if !ok {
		return true, nil
	}
	topLevel, err := service.readTopLevelModules(siteRoot, distDirectory)
	if err != nil {
		return false, err
	}
	if len(topLevel) > 0 {
		for _, module := range topLevel {
			exists, existsErr := service.moduleExists(siteRoot, module)
			if existsErr != nil || !exists {
				return false, existsErr
			}
		}
		return true, nil
	}
	moduleName := crewAIDistributionModules[name]
	if moduleName == "" {
		moduleName = strings.ReplaceAll(name, "-", "_")
	}
	return service.moduleExists(siteRoot, moduleName)
}

// readTopLevelModules reads the top-level module names from a distribution's top_level.txt, when it has one.
func (service *productEnvironmentService) readTopLevelModules(siteRoot string, distDirectory string) ([]string, error) {
	content, err := service.dependencies.ProjectStore.ReadFile(siteRoot + "/" + distDirectory + "/top_level.txt")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	modules := []string{}
	for _, line := range strings.Split(string(content), "\n") {
		module := strings.TrimSpace(line)
		if module != "" {
			modules = append(modules, module)
		}
	}
	return modules, nil
}

// checkCrewAILatePackage checks a package an AI step loads only at run time: present, complete, and with its deps.
func (service *productEnvironmentService) checkCrewAILatePackage(siteRoot string, packages map[string]installedCrewAIPackage, packageName string, seen map[string]bool) (string, error) {
	name := normalizeDistributionName(packageName)
	if seen[name] {
		return "", nil
	}
	seen[name] = true
	installed, found := packages[name]
	if !found {
		return packageName + " is not installed, and an AI step needs it", nil
	}
	complete, err := service.distributionComplete(siteRoot, installed)
	if err != nil {
		return "", err
	}
	if !complete {
		return packageName + " is not complete, and an AI step needs it", nil
	}
	requires, err := service.readRequiresDist(siteRoot, installed.distDirectory)
	if err != nil {
		return "", err
	}
	for _, requirement := range requires {
		problem, dependencyErr := service.checkCrewAILatePackage(siteRoot, packages, requirement, seen)
		if dependencyErr != nil || problem != "" {
			return problem, dependencyErr
		}
	}
	return "", nil
}

// moduleExists reports whether a module such as "mcp.client.stdio" has its files in the package folder.
func (service *productEnvironmentService) moduleExists(siteRoot string, module string) (bool, error) {
	parts := strings.Split(module, ".")
	if len(parts) == 0 || parts[0] == "" {
		return true, nil
	}
	base := siteRoot
	for index, part := range parts {
		fileName := base + "/" + part
		if index == len(parts)-1 {
			return service.moduleFileOrPackageExists(fileName)
		}
		exists, err := service.modulePackageExists(fileName)
		if err != nil || !exists {
			return false, err
		}
		base = fileName
	}
	return false, nil
}

// moduleFileOrPackageExists reports whether the module is a single .py file or a package folder.
func (service *productEnvironmentService) moduleFileOrPackageExists(fileName string) (bool, error) {
	fileExists, err := service.dependencies.ProjectStore.FileExists(fileName + ".py")
	if err != nil {
		return false, err
	}
	packageExists, err := service.dependencies.ProjectStore.FileExists(fileName + "/__init__.py")
	if err != nil {
		return false, err
	}
	return fileExists || packageExists, nil
}

// modulePackageExists reports whether a parent module package or namespace folder exists.
func (service *productEnvironmentService) modulePackageExists(fileName string) (bool, error) {
	initExists, err := service.dependencies.ProjectStore.FileExists(fileName + "/__init__.py")
	if err != nil {
		return false, err
	}
	if initExists {
		return true, nil
	}
	return service.dependencies.ProjectStore.FileExists(fileName)
}

// readRequiresDist returns the unconditional package names listed in one distribution's METADATA.
func (service *productEnvironmentService) readRequiresDist(siteRoot string, distDirectory string) ([]string, error) {
	metadata, err := service.dependencies.ProjectStore.ReadFile(siteRoot + "/" + distDirectory + "/METADATA")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	requires := []string{}
	for _, line := range strings.Split(string(metadata), "\n") {
		value, isRequirement := strings.CutPrefix(strings.TrimSpace(line), "Requires-Dist:")
		if !isRequirement {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.Contains(value, ";") {
			continue // a conditional requirement may rightly be missing
		}
		name := requirementName(value)
		if name != "" {
			requires = append(requires, name)
		}
	}
	return requires, nil
}

// requirementName reads the package name before any version operator or extra marker.
func requirementName(requirement string) string {
	end := len(requirement)
	for index, character := range requirement {
		if !isRequirementNameCharacter(character) {
			end = index
			break
		}
	}
	return strings.ToLower(requirement[:end])
}

// isRequirementNameCharacter reports whether a character may appear in a Python package name.
func isRequirementNameCharacter(character rune) bool {
	return strings.ContainsRune("-_.", character) || isASCIILetterOrDigit(character)
}

// isASCIILetterOrDigit reports whether a character is an ASCII letter or digit.
func isASCIILetterOrDigit(character rune) bool {
	return (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9')
}

// distributionFilesExist checks the Python files named in a distribution's RECORD, when it has one.
func (service *productEnvironmentService) distributionFilesExist(siteRoot string, distDirectory string) (bool, error) {
	record, err := service.dependencies.ProjectStore.ReadFile(siteRoot + "/" + distDirectory + "/RECORD")
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(record), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		relativePath, _, _ := strings.Cut(line, ",")
		relativePath = strings.TrimSpace(relativePath)
		if !strings.HasSuffix(relativePath, ".py") {
			continue
		}
		exists, existsErr := service.dependencies.ProjectStore.FileExists(siteRoot + "/" + relativePath)
		if existsErr != nil {
			return false, existsErr
		}
		if !exists {
			return false, nil
		}
	}
	return true, nil
}

// checkCrewAIEnvironmentResult is the free answer for one CrewAI environment.
func (service *productEnvironmentService) checkCrewAIEnvironmentResult(ctx context.Context, run productEnvironmentRun) (pythonStart, error) {
	if ctx.Err() != nil {
		return pythonStart{}, ctx.Err()
	}
	if run.framework != intakemodels.FrameworkCrewAI {
		return service.startEnvironment(ctx, run)
	}
	return service.checkCrewAIEnvironment(run)
}
