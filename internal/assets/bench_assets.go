package assets

import "embed"

// BenchTaskDirectory is the root folder of the embedded ForgeBench tasks.
const BenchTaskDirectory = "bench/tasks"

// BenchTaskFiles holds the seed ForgeBench tasks (one folder per task: task.yaml, persona.yaml, reference_spec.yaml).
// A task is added by adding a folder; there is no list to update.
//
//go:embed bench/tasks
var BenchTaskFiles embed.FS
