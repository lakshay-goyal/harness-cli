package verify_test

import (
	"context"
	"testing"
)

// T1: the agent eval runner reads agent_events.jsonl of a project built by an older Forge (version 1), by the new
// one (version 2), or one file that has both. Version 3 is still refused (see the failures table in
// agent_sdk_eval_runner_test.go).
func TestRunAgentEvalAcceptsEventLinesOfVersionOneAndTwo(t *testing.T) {
	testCases := []struct {
		name            string
		versionOfEvents func(index int) int
	}{
		{"all version 1", func(index int) int { return 1 }},
		{"all version 2", func(index int) int { return 2 }},
		{"version 1 then version 2 in one file", func(index int) int {
			if index < 3 {
				return 1
			}
			return 2
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			events := agentEvalDefaultEvents()
			for index := range events {
				events[index].SchemaVersion = testCase.versionOfEvents(index)
			}
			environment := newAgentEvalEnvironment(t, agentEvalScript{events: events, hasStructured: true})

			err := environment.run(context.Background(), agentEvalTriageNode())

			if err != nil {
				t.Errorf("expected the run to be read, got %v", err)
			}
			if len(environment.appendedEvents(t)) == 0 {
				t.Error("expected the events to be appended")
			}
		})
	}
}
