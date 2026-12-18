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
	directories := []string{}
	if lister, ok := store.(interface {
		ListDirectories(string) ([]string, error)
	}); ok {
		found, err := lister.ListDirectories(".forge-bench/runs")
		if err == nil {
			directories = append(directories, found...)
		}
	}
	if len(directories) == 0 {
		files, err := store.ListFiles(".forge-bench/runs")
		if err != nil {
			return empty, nil
		}
		for _, file := range files {
			if strings.HasSuffix(file, benchmodels.BenchModelTableFileName) {
				directories = append(directories, path.Dir(file))
			}
		}
	}
	sort.Strings(directories)
	for index := len(directories) - 1; index >= 0; index-- {
		content, err := store.ReadFile(path.Join(directories[index], benchmodels.BenchModelTableFileName))
		if err != nil {
			continue
		}
		var table benchmodels.BenchModelTable
		if json.Unmarshal(content, &table) != nil {
			continue
		}
		return table, nil
	}
	return empty, nil
}

// LoadBenchPassTableFromText exists for callers that already hold the table bytes.
func LoadBenchPassTableFromText(text []byte) (benchmodels.BenchModelTable, error) {
	var table benchmodels.BenchModelTable
	err := json.Unmarshal(text, &table)
	return table, err
}
