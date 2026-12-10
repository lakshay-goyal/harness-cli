// Package adapters holds the factories that pick which agent core and which judge Forge uses (the real sidecar or
// Codex adapter, or a scripted one for tests). Each kind of adapter lives in its own sub-folder:
// coreadapters, judgeadapters, scriptedadapters, deployadapters, prompteradapters, processadapters,
// webadapters and eventadapters.
//
// Adapters speak only Forge types, return raw or classification errors, and never log.
package adapters
