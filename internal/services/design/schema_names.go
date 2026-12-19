package design

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
)

// schemaRenameLineStart starts the line that tells the user which schema names Forge corrected.
const schemaRenameLineStart = "Schema names corrected: "

// correctableSchemaNamePattern matches the names Forge can turn into a type name by itself: ASCII words that start
// with a letter, joined by "_", "-" or a space. Any other name stays as it is and lint rule L0-17 reports it.
var correctableSchemaNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_ -]*$`)

// NormalizeSchemaNames turns every schema name into a type name (news_item becomes NewsItem), in the schema list and
// in every node that uses it. It returns a corrected copy and the renames, old name to new name; the given spec is
// never changed. When two names would become the same, nothing is renamed and each clash is a problem.
func NormalizeSchemaNames(spec *designmodels.WorkflowSpec) (*designmodels.WorkflowSpec, map[string]string, []designmodels.SpecValidationProblem) {
	noRenames := map[string]string{}
	if spec == nil {
		return nil, noRenames, nil
	}
	// 1. Find the new name of every schema, and the names that would clash.
	renames, problems := planSchemaRenames(spec.Schemas)
	if len(problems) > 0 {
		return spec, noRenames, problems
	}
	if len(renames) == 0 {
		return spec, noRenames, nil
	}
	// 2. Rename in a copy of the parts that hold a schema name.
	corrected := *spec
	corrected.Schemas = map[string]designmodels.JSONSchemaSubset{}
	for schemaName, schema := range spec.Schemas {
		corrected.Schemas[nameAfterRename(renames, schemaName)] = schema
	}
	corrected.Nodes = append([]designmodels.SpecNode{}, spec.Nodes...)
	for nodeIndex := range corrected.Nodes {
		corrected.Nodes[nodeIndex].Out.Schema = nameAfterRename(renames, corrected.Nodes[nodeIndex].Out.Schema)
	}
	return &corrected, renames, nil
}

// DescribeSchemaRenames is the one line that tells the user which schema names changed, in name order; "" for none.
func DescribeSchemaRenames(renames map[string]string) string {
	if len(renames) == 0 {
		return ""
	}
	oldNames := []string{}
	for oldName := range renames {
		oldNames = append(oldNames, oldName)
	}
	sort.Strings(oldNames)
	changes := []string{}
	for _, oldName := range oldNames {
		changes = append(changes, oldName+" is now "+renames[oldName])
	}
	return schemaRenameLineStart + strings.Join(changes, ", ") + "."
}

// planSchemaRenames returns the new name of every schema that needs one, and one problem per name that would become
// equal to another name.
func planSchemaRenames(schemas map[string]designmodels.JSONSchemaSubset) (map[string]string, []designmodels.SpecValidationProblem) {
	renames := map[string]string{}
	problems := []designmodels.SpecValidationProblem{}
	ownerOfNewName := map[string]string{}
	for _, schemaName := range sortedKeysOfSchemas(schemas) {
		newName := SchemaTypeName(schemaName)
		if owner, isTaken := ownerOfNewName[newName]; isTaken {
			message := fmt.Sprintf("schema names %q and %q would both become %s; give one of them another name", owner, schemaName, newName)
			problems = append(problems, specProblem("schemas."+schemaName, message))
			continue
		}
		ownerOfNewName[newName] = schemaName
		if newName != schemaName {
			renames[schemaName] = newName
		}
	}
	return renames, problems
}

// SchemaTypeName returns the type name of a schema: the name itself when it is already one, else its words joined
// with a capital letter each (record becomes RecordData, because the generated code uses Record itself). A name Forge
// cannot correct comes back unchanged.
func SchemaTypeName(schemaName string) string {
	if definitions.IsSchemaTypeName(schemaName) || !correctableSchemaNamePattern.MatchString(schemaName) {
		return schemaName
	}
	typeName := ""
	for _, word := range strings.FieldsFunc(schemaName, isSchemaWordSeparator) {
		typeName += strings.ToUpper(word[:1]) + word[1:]
	}
	return definitions.AvoidReservedSchemaName(typeName)
}

// isSchemaWordSeparator reports whether the character separates two words of a schema name.
func isSchemaWordSeparator(character rune) bool {
	return character == '_' || character == '-' || character == ' '
}

// nameAfterRename returns the new name of a schema, or the same name when it was not renamed.
func nameAfterRename(renames map[string]string, schemaName string) string {
	newName, wasRenamed := renames[schemaName]
	if !wasRenamed {
		return schemaName
	}
	return newName
}
