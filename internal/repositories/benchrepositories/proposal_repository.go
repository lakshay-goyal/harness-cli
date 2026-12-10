package benchrepositories

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// RecipeProposalsDirectory is where proposals live, relative to the forge folder.
const RecipeProposalsDirectory = "proposals/recipes"

// proposalFileExtension ends the name of every proposal file.
const proposalFileExtension = ".md"

var (
	proposalVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)
	proposalHashPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ProposalRepository saves and loads recipe proposals and approved recipe files.
type ProposalRepository interface {
	// ListRecipeProposals returns the files directly in proposals/recipes/<recipe id>/, by target version.
	ListRecipeProposals(recipeID string) ([]benchmodels.RecipeProposal, error)
	// SaveRecipeProposal writes one proposal file atomically: front matter plus a rendered body.
	SaveRecipeProposal(proposal *benchmodels.RecipeProposal) error
	// SaveApprovedRecipe writes proposals/recipes/<proposal id>/RECIPE.md atomically.
	SaveApprovedRecipe(proposalID string, recipe *intakemodels.Recipe) error
	// ProposalLocation is the absolute path of the proposal .md file.
	ProposalLocation(proposalID string) string
	// ApprovedRecipeLocation is the absolute path of the approved RECIPE.md file.
	ApprovedRecipeLocation(proposalID string) string
}

type proposalRepository struct {
	forgeFileStore storage.FileStore
}

// NewProposalRepository creates a ProposalRepository on top of the forge folder's file store.
func NewProposalRepository(forgeFileStore storage.FileStore) ProposalRepository {
	return &proposalRepository{forgeFileStore: forgeFileStore}
}

// ParseRecipeVersion splits "v1.10.0" into integers. isValid is false when the shape is wrong.
func ParseRecipeVersion(version string) (major int, minor int, patch int, isValid bool) {
	parts := proposalVersionPattern.FindStringSubmatch(version)
	if parts == nil {
		return 0, 0, 0, false
	}
	major, majorError := strconv.Atoi(parts[1])
	minor, minorError := strconv.Atoi(parts[2])
	patch, patchError := strconv.Atoi(parts[3])
	if majorError != nil || minorError != nil || patchError != nil {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

// ListRecipeProposals reads every .md file directly inside the recipe's proposal folder.
func (repository *proposalRepository) ListRecipeProposals(recipeID string) ([]benchmodels.RecipeProposal, error) {
	filePaths, err := repository.forgeFileStore.ListFiles(RecipeProposalsDirectory + "/" + recipeID)
	if err != nil {
		return nil, err
	}

	proposals := []benchmodels.RecipeProposal{}
	for _, filePath := range filePaths {
		if !strings.HasSuffix(filePath, proposalFileExtension) {
			continue
		}
		proposal, err := repository.readProposalFile(filePath)
		if err != nil {
			return nil, err
		}
		proposals = append(proposals, *proposal)
	}

	sort.SliceStable(proposals, func(first int, second int) bool {
		return proposalVersionIsLower(proposals[first].TargetVersion, proposals[second].TargetVersion)
	})
	return proposals, nil
}

// SaveRecipeProposal renders the proposal file and writes it in one atomic write.
func (repository *proposalRepository) SaveRecipeProposal(proposal *benchmodels.RecipeProposal) error {
	frontMatter, err := sharedrepositories.EncodeYAML(proposal)
	if err != nil {
		return err
	}
	fileText := "---\n" + string(frontMatter) + "---\n" + renderProposalBody(*proposal)
	return repository.forgeFileStore.WriteFile(proposalFilePath(proposal.ID), []byte(fileText))
}

// SaveApprovedRecipe writes the recipe as front matter plus its unchanged body.
func (repository *proposalRepository) SaveApprovedRecipe(proposalID string, recipe *intakemodels.Recipe) error {
	frontMatter, err := sharedrepositories.EncodeYAML(recipe)
	if err != nil {
		return err
	}
	fileText := "---\n" + string(frontMatter) + "---\n" + recipe.Body
	return repository.forgeFileStore.WriteFile(approvedRecipePath(proposalID), []byte(fileText))
}

// ProposalLocation returns the absolute path of the proposal file.
func (repository *proposalRepository) ProposalLocation(proposalID string) string {
	return repository.forgeFileStore.RootDirectory() + "/" + proposalFilePath(proposalID)
}

// ApprovedRecipeLocation returns the absolute path of the approved RECIPE.md.
func (repository *proposalRepository) ApprovedRecipeLocation(proposalID string) string {
	return repository.forgeFileStore.RootDirectory() + "/" + approvedRecipePath(proposalID)
}

// proposalFilePath is the path of the proposal file, relative to the forge folder.
func proposalFilePath(proposalID string) string {
	return RecipeProposalsDirectory + "/" + proposalID + proposalFileExtension
}

// approvedRecipePath is the path of the approved RECIPE.md, relative to the forge folder.
func approvedRecipePath(proposalID string) string {
	return RecipeProposalsDirectory + "/" + proposalID + "/" + intakerepositories.RecipeFileName
}

// readProposalFile reads one file and checks every rule of R22.
func (repository *proposalRepository) readProposalFile(filePath string) (*benchmodels.RecipeProposal, error) {
	data, err := repository.forgeFileStore.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	frontMatter, _, err := intakerepositories.SplitFrontMatter(string(data))
	if err != nil {
		return nil, bencherrors.NewErrRecipeProposalInvalid(filePath, "front matter: "+err.Error())
	}
	var proposal benchmodels.RecipeProposal
	if err := sharedrepositories.DecodeYAMLStrict([]byte(frontMatter), &proposal); err != nil {
		return nil, bencherrors.NewErrRecipeProposalInvalid(filePath, "front matter: "+err.Error())
	}
	if reason := proposalProblem(proposal, filePath); reason != "" {
		return nil, bencherrors.NewErrRecipeProposalInvalid(filePath, reason)
	}
	return &proposal, nil
}

// proposalProblem returns the first reason a decoded proposal is not usable, or "" when it is fine.
func proposalProblem(proposal benchmodels.RecipeProposal, filePath string) string {
	if proposal.SchemaVersion != benchmodels.CurrentRecipeProposalSchemaVersion {
		return fmt.Sprintf("schema_version %d is not %d", proposal.SchemaVersion, benchmodels.CurrentRecipeProposalSchemaVersion)
	}
	if !proposalStatusIsKnown(proposal.Status) {
		return fmt.Sprintf("status %q is unknown", proposal.Status)
	}
	for index, addition := range proposal.Additions {
		if addition.Target != benchmodels.ProposalTargetChecklist && addition.Target != benchmodels.ProposalTargetKnownLimits {
			return fmt.Sprintf("addition %d target %q is unknown", index, addition.Target)
		}
	}
	expectedID := strings.TrimSuffix(strings.TrimPrefix(filePath, RecipeProposalsDirectory+"/"), proposalFileExtension)
	if proposal.ID != expectedID {
		return fmt.Sprintf("id %q does not match its path", proposal.ID)
	}
	if reason := proposalShapeProblem(proposal); reason != "" {
		return reason
	}
	return proposalNameProblem(proposal)
}

// proposalNameProblem checks that recipe_id and target_version agree with the id (D?? in the S60 review).
func proposalNameProblem(proposal benchmodels.RecipeProposal) string {
	if !strings.HasPrefix(proposal.ID, proposal.RecipeID+"/") {
		return fmt.Sprintf("recipe_id %q does not match its id", proposal.RecipeID)
	}
	if !strings.HasSuffix(proposal.ID, "/"+proposal.TargetVersion) {
		return fmt.Sprintf("target_version %q does not match its id", proposal.TargetVersion)
	}
	return ""
}

// proposalShapeProblem checks the version shapes, the hash and that there is something to review.
func proposalShapeProblem(proposal benchmodels.RecipeProposal) string {
	if _, _, _, isValid := ParseRecipeVersion(proposal.BaseVersion); !isValid {
		return fmt.Sprintf("base_version %q must look like v1.0.0", proposal.BaseVersion)
	}
	if _, _, _, isValid := ParseRecipeVersion(proposal.TargetVersion); !isValid {
		return fmt.Sprintf("target_version %q must look like v1.0.0", proposal.TargetVersion)
	}
	if !proposalHashPattern.MatchString(proposal.BaseHash) {
		return "base_hash must be 64 lowercase hex characters"
	}
	if len(proposal.Additions) == 0 {
		return "has no additions"
	}
	return ""
}

// proposalStatusIsKnown reports whether the status is one of the four known ones.
func proposalStatusIsKnown(status string) bool {
	switch status {
	case benchmodels.ProposalStatusPending, benchmodels.ProposalStatusApproved, benchmodels.ProposalStatusRejected, benchmodels.ProposalStatusStale:
		return true
	}
	return false
}

// proposalVersionIsLower compares two valid versions by major, minor and patch as integers.
func proposalVersionIsLower(first string, second string) bool {
	firstMajor, firstMinor, firstPatch, _ := ParseRecipeVersion(first)
	secondMajor, secondMinor, secondPatch, _ := ParseRecipeVersion(second)
	if firstMajor != secondMajor {
		return firstMajor < secondMajor
	}
	if firstMinor != secondMinor {
		return firstMinor < secondMinor
	}
	return firstPatch < secondPatch
}

// RenderProposalDiff returns the diff lines: for each target with additions (checklist first),
// a line " <target>:" and one "+  - <text>" line per addition.
func RenderProposalDiff(proposal benchmodels.RecipeProposal) string {
	var diff strings.Builder
	for _, target := range []string{benchmodels.ProposalTargetChecklist, benchmodels.ProposalTargetKnownLimits} {
		var additionLines strings.Builder
		for _, addition := range proposal.Additions {
			if addition.Target == target {
				additionLines.WriteString("+  - " + addition.Text + "\n")
			}
		}
		if additionLines.Len() > 0 {
			diff.WriteString(" " + target + ":\n" + additionLines.String())
		}
	}
	return diff.String()
}

// renderProposalBody writes the human-readable part of the file. Forge never reads it back.
func renderProposalBody(proposal benchmodels.RecipeProposal) string {
	var body strings.Builder
	body.WriteString("# Recipe update proposal: " + proposal.RecipeID + " " + proposal.BaseVersion + " to " + proposal.TargetVersion + "\n\n")
	body.WriteString("Status: " + proposal.Status + ". Review it with `forge recipes promote`. Forge reads only the front matter above; editing this text changes nothing.\n\n")
	body.WriteString("## Diff\n```diff\n" + RenderProposalDiff(proposal) + "```\n\n")
	body.WriteString("## Evidence\n")
	for _, addition := range proposal.Additions {
		line := fmt.Sprintf("- %s (%s, %s) seen in %d projects", addition.Text, addition.Level, addition.Facet, addition.RunCount)
		if len(addition.SourceURLs) > 0 {
			line += "; sources: " + strings.Join(addition.SourceURLs, ", ")
		}
		body.WriteString(line + "\n")
	}
	return body.String()
}
