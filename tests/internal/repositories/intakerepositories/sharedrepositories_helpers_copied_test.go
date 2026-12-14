package intakerepositories_test

import (
	"fmt"
	"strings"
)

// Test helpers copied from the sharedrepositories package tests, because a test can only use helpers of its own package.

// aliasBombYAML builds 9 levels of 9 references each, which expands to 9^9 values.
func aliasBombYAML() string {
	const levelNames = "abcdefghi"
	const referencesPerLevel = 9
	var builder strings.Builder
	builder.WriteString("a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n")
	for levelIndex := 1; levelIndex < len(levelNames); levelIndex++ {
		previousName := string(levelNames[levelIndex-1])
		references := []string{}
		for referenceIndex := 0; referenceIndex < referencesPerLevel; referenceIndex++ {
			references = append(references, "*"+previousName)
		}
		currentName := string(levelNames[levelIndex])
		fmt.Fprintf(&builder, "%s: &%s [%s]\n", currentName, currentName, strings.Join(references, ","))
	}
	return builder.String()
}
