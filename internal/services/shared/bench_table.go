package shared

import (
	"encoding/json"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/types"
)

// LoadBenchPassTable reads the newest S08 model_table.json saved under .forge-bench/runs in the project store.
// A missing folder or file gives an empty table.
func LoadBenchPassTable(store types.FileStore) (benchmodels.BenchModelTable, error) {
	empty := benchmodels.BenchModelTable{}
	if store == nil {
		return empty, nil
	}
	directories := benchRunDirectories(store)
	sort.Strings(directories)
	for index := len(directories) - 1; index >= 0; index-- {
		table, ok := readBenchPassTable(store, directories[index])
		if ok {
			return table, nil
		}
	}
	return empty, nil
}

// benchRunDirectories lists the run folders under .forge-bench/runs, falling back to the files' folders when
// the store cannot list directories.
func benchRunDirectories(store types.FileStore) []string {
	if lister, ok := store.(interface {
		ListDirectories(string) ([]string, error)
	}); ok {
		found, err := lister.ListDirectories(".forge-bench/runs")
		if err == nil {
			return found
		}
	}
	files, err := store.ListFiles(".forge-bench/runs")
	if err != nil {
		// A missing folder means no saved table.
		return nil
	}
	directories := []string{}
	for _, file := range files {
		if strings.HasSuffix(file, benchmodels.BenchModelTableFileName) {
			directories = append(directories, path.Dir(file))
		}
	}
	return directories
}

// readBenchPassTable reads and decodes the table in one run folder, reporting false when it is unusable.
func readBenchPassTable(store types.FileStore, directory string) (benchmodels.BenchModelTable, bool) {
	content, err := store.ReadFile(path.Join(directory, benchmodels.BenchModelTableFileName))
	if err != nil {
		return benchmodels.BenchModelTable{}, false
	}
	var table benchmodels.BenchModelTable
	if json.Unmarshal(content, &table) != nil {
		return benchmodels.BenchModelTable{}, false
	}
	return table, true
}

// LoadBenchPassTableFromText exists for callers that already hold the table bytes.
func LoadBenchPassTableFromText(text []byte) (benchmodels.BenchModelTable, error) {
	var table benchmodels.BenchModelTable
	err := json.Unmarshal(text, &table)
	return table, err
}
