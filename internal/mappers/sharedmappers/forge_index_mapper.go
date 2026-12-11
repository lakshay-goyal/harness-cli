package sharedmappers

import (
	"path"
	"strings"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
)

// The three tokens of the header asset (S02 fixes their text).
const (
	projectNameToken = "{{project_name}}"
	goalToken        = "{{goal}}"
	forgeFolderToken = "{{forge_folder}}"
)

const (
	// emptyGoalPlaceholder is the goal line when the user gave no goal (D04).
	emptyGoalPlaceholder = "No goal yet. Write it here, or set it with `forge intake \"<goal>\"`."
	// defaultForgeFolderPath is the forge folder when the caller gives a blank one.
	defaultForgeFolderPath = ".forge"
	initPointFileName      = "state.json"
	initPointDescription   = "phases and gates of this project."
)

// ToNewForgeIndex builds the index of a new project: the filled header, then a Forge block with one point.
func ToNewForgeIndex(projectName string, goal string, forgeFolderPath string) sharedmodels.ForgeIndex {
	cleanFolderPath := cleanForgeFolderPath(forgeFolderPath)

	// One pass, so a token typed inside the goal is never expanded.
	headerFiller := strings.NewReplacer(
		projectNameToken, projectName,
		goalToken, toSingleLineGoal(goal),
		forgeFolderToken, cleanFolderPath,
	)

	return sharedmodels.ForgeIndex{
		TextBeforeBlock: headerFiller.Replace(assets.ForgeIndexHeaderTemplate),
		HasForgeBlock:   true,
		Points: []sharedmodels.ForgeIndexPoint{
			{Path: path.Join(cleanFolderPath, initPointFileName), Description: initPointDescription},
		},
		TextAfterBlock: "",
	}
}

// cleanForgeFolderPath turns a blank path into ".forge" and removes a trailing slash.
func cleanForgeFolderPath(forgeFolderPath string) string {
	trimmedPath := strings.TrimSpace(forgeFolderPath)
	if trimmedPath == "" {
		trimmedPath = defaultForgeFolderPath
	}
	return path.Clean(trimmedPath)
}

// toSingleLineGoal gives the goal on one line: edges trimmed, each line break one space, nothing cut (D16).
func toSingleLineGoal(goal string) string {
	trimmedGoal := strings.TrimSpace(goal)
	if trimmedGoal == "" {
		return emptyGoalPlaceholder
	}
	withoutWindowsBreaks := strings.ReplaceAll(trimmedGoal, "\r\n", " ")
	withoutUnixBreaks := strings.ReplaceAll(withoutWindowsBreaks, "\n", " ")
	return strings.ReplaceAll(withoutUnixBreaks, "\r", " ")
}
