package intakecommands

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/services/intake"
)

// recipeTablePadding is the number of spaces between the columns of `forge recipes list`.
const recipeTablePadding = 2

// NewRecipesCommand builds `forge recipes` with its subcommands `list` and `show`.
func NewRecipesCommand(recipeService intake.RecipeService) *cobra.Command {
	recipesCommand := &cobra.Command{
		Use:   "recipes",
		Short: "List and show the recipes built into Forge",
	}
	recipesCommand.AddCommand(newRecipesListCommand(recipeService))
	recipesCommand.AddCommand(newRecipesShowCommand(recipeService))
	return recipesCommand
}

// newRecipesListCommand builds `forge recipes list [--json]`.
func newRecipesListCommand(recipeService intake.RecipeService) *cobra.Command {
	var printJSON bool

	listCommand := &cobra.Command{
		Use:   "list",
		Short: "List every recipe with its version and title",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask the service for the summaries.
			summaries, err := recipeService.ListRecipes()
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it.
			listDTO := intakemappers.ToRecipeListDTO(summaries)
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), listDTO)
			}
			return printRecipeTable(command.OutOrStdout(), listDTO)
		},
	}

	listCommand.Flags().BoolVar(&printJSON, "json", false, "print the list as JSON")
	return listCommand
}

// newRecipesShowCommand builds `forge recipes show <id> [--json]`.
func newRecipesShowCommand(recipeService intake.RecipeService) *cobra.Command {
	var printJSON bool

	showCommand := &cobra.Command{
		Use:   "show <id>",
		Short: "Show one recipe, for example social/x-posting",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask the service for the recipe (it checks the id).
			recipe, err := recipeService.GetRecipe(arguments[0])
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it.
			detailDTO := intakemappers.ToRecipeDetailDTO(recipe)
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), detailDTO)
			}
			printRecipeDetail(command.OutOrStdout(), detailDTO)
			return nil
		},
	}

	showCommand.Flags().BoolVar(&printJSON, "json", false, "print the recipe as JSON")
	return showCommand
}

// printRecipeTable prints the header and one row per recipe: ID, VERSION, TITLE.
func printRecipeTable(output io.Writer, listDTO intakedtos.RecipeListDTO) error {
	table := tabwriter.NewWriter(output, 0, 0, recipeTablePadding, ' ', 0)
	fmt.Fprintln(table, "ID\tVERSION\tTITLE")
	for _, row := range listDTO.Recipes {
		fmt.Fprintf(table, "%s\t%s\t%s\n", row.ID, row.Version, row.Title)
	}
	return table.Flush()
}

// printRecipeDetail prints one recipe: header lines, slots, checklist, known limits, then the body.
func printRecipeDetail(output io.Writer, detailDTO intakedtos.RecipeDetailDTO) {
	fmt.Fprintf(output, "Recipe:       %s@%s\n", detailDTO.ID, detailDTO.Version)
	fmt.Fprintf(output, "Title:        %s\n", detailDTO.Title)
	fmt.Fprintf(output, "Description:  %s\n", detailDTO.Description)
	fmt.Fprintf(output, "Keywords:     %s\n", strings.Join(detailDTO.Keywords, ", "))
	fmt.Fprintf(output, "Hash:         %s\n", detailDTO.ContentHash)

	fmt.Fprintln(output, "Slots:")
	for _, slot := range detailDTO.Slots {
		fmt.Fprintf(output, "  - %s\n", describeRecipeSlot(slot))
	}
	printRecipeBulletList(output, "Checklist:", detailDTO.Checklist)
	printRecipeBulletList(output, "Known limits:", detailDTO.KnownLimits)

	fmt.Fprintf(output, "\n%s", detailDTO.Body)
}

// describeRecipeSlot writes one slot as "id (required, leverage 85): question [a | b] default: a".
func describeRecipeSlot(slot intakedtos.RecipeSlotDTO) string {
	requirement := "optional"
	if slot.Required {
		requirement = "required"
	}
	notes := fmt.Sprintf("%s, leverage %d", requirement, slot.Leverage)
	if slot.IntentField != "" {
		notes += ", fills " + slot.IntentField
	}

	description := fmt.Sprintf("%s (%s): %s", slot.ID, notes, slot.Question)
	if len(slot.Options) > 0 {
		description += " [" + strings.Join(slot.Options, " | ") + "]"
	}
	if slot.Default != "" {
		description += " default: " + slot.Default
	}
	return description
}

// printRecipeBulletList prints a heading and one "  - " line per entry.
func printRecipeBulletList(output io.Writer, heading string, entries []string) {
	fmt.Fprintln(output, heading)
	for _, entry := range entries {
		fmt.Fprintf(output, "  - %s\n", entry)
	}
}
