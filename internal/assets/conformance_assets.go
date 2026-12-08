package assets

import _ "embed"

// CronConformanceJSON holds the schedule cases that the Go cron package and the TS runtime (S26) must both pass.
//
//go:embed conformance/cron_cases.json
var CronConformanceJSON []byte
