package scriptedadapters

import (
	"context"
	"strings"
	"sync"

	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/apperrors/sharederrors"
)

// scriptedJudgeAdapter replays the "judge" entries of a script file, so judging is offline in tests.
type scriptedJudgeAdapter struct {
	scriptPath string
	script     scriptFile
	// lock guards entryUses: several workers may ask for verdicts at once.
	lock      sync.Mutex
	entryUses []int
}

// NewScriptedJudgeAdapter loads a script file and returns a judge that replays its "judge" entries.
func NewScriptedJudgeAdapter(scriptPath string) (judgeadapters.JudgeAdapter, error) {
	script, err := loadScript(scriptPath)
	if err != nil {
		return nil, err
	}
	return &scriptedJudgeAdapter{
		scriptPath: scriptPath,
		script:     script,
		entryUses:  make([]int, len(script.Judge)),
	}, nil
}

// Judge returns the verdict of the first judge entry that matches the request.
func (adapter *scriptedJudgeAdapter) Judge(ctx context.Context, request judgeadapters.JudgeRequest) (judgeadapters.JudgeResult, error) {
	// 1. A cancelled context gets no verdict.
	if err := ctx.Err(); err != nil {
		return judgeadapters.JudgeResult{}, err
	}
	// 2. Find the first matching entry and spend one of its uses.
	entry, err := adapter.findJudgeEntry(request)
	if err != nil {
		return judgeadapters.JudgeResult{}, err
	}
	// 3. A failure entry fails like a broken judge; a result entry gives its verdict.
	if entry.Failure != nil {
		return judgeadapters.JudgeResult{}, sharederrors.NewErrCoreUpstream(entry.Failure.Message)
	}
	return *entry.Result, nil
}

// findJudgeEntry returns the first entry whose texts are found in the rubric and the raw materials
// and that has uses left, and spends one use of it.
func (adapter *scriptedJudgeAdapter) findJudgeEntry(request judgeadapters.JudgeRequest) (scriptJudgeEntry, error) {
	adapter.lock.Lock()
	defer adapter.lock.Unlock()

	for entryIndex, entry := range adapter.script.Judge {
		if !strings.Contains(request.RubricText, entry.RubricContains) {
			continue
		}
		if !strings.Contains(string(request.MaterialsJSON), entry.MaterialsContains) {
			continue
		}
		if entry.MaxUses > 0 && adapter.entryUses[entryIndex] >= entry.MaxUses {
			continue
		}
		adapter.entryUses[entryIndex]++
		return entry, nil
	}
	return scriptJudgeEntry{}, sharederrors.NewErrScriptedCallUnmatched(adapter.scriptPath, sharederrors.ScriptedKindJudge, "", promptExcerpt(request.RubricText))
}
