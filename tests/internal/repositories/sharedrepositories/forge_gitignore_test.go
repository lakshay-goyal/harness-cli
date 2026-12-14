package sharedrepositories_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/storage"
)

func TestAddForgeGitignoreLineKeepsEveryLineWhenCalledAtOnce(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	wantedLines := make([]string, 20)
	for index := range wantedLines {
		wantedLines[index] = fmt.Sprintf("line_%02d", index)
	}
	var waitGroup sync.WaitGroup

	for _, line := range wantedLines {
		waitGroup.Add(1)
		go func(line string) {
			defer waitGroup.Done()
			if err := sharedrepositories.AddForgeGitignoreLine(fileStore, line); err != nil {
				t.Error(err)
			}
		}(line)
	}
	waitGroup.Wait()

	content, err := fileStore.ReadFile(sharedrepositories.ForgeGitignoreFileName)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range wantedLines {
		if !sharedrepositories.GitignoreHasLine(string(content), line) {
			t.Fatalf(".gitignore = %q, missing %q", content, line)
		}
	}
	if strings.Count(string(content), "\n") != len(wantedLines) {
		t.Fatalf(".gitignore = %q, want each line once", content)
	}
}
