package design_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

func blockSpec(block string, kind string, settings map[string]any) *designmodels.WorkflowSpec {
	spec := newMinimalValidSpec()
	spec.Nodes = append(spec.Nodes,
		designmodels.SpecNode{ID: "compose", Kind: designmodels.NodeKindTransform},
		designmodels.SpecNode{ID: "send", Kind: kind, Block: block, Settings: settings},
	)
	return spec
}

// T2: a block node is checked against block.json before it is saved; bindings are allowed and turned into runtime form.
func TestCheckSpecAcceptsBlockSettingsWithBindings(t *testing.T) {
	spec := blockSpec("email.send", designmodels.NodeKindAction, map[string]any{
		"to": "news@example.com", "subject": "{{ compose.out.subject }}", "body": "Daily digest",
	})
	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)
	if len(problems) != 0 {
		t.Fatalf("expected no problems for a valid block spec, got %+v", problems)
	}
}

// T2: settings are checked against the block schema and unsafe settings are refused.
func TestCheckSpecRefusesInvalidBlockSettingsAndUnsafeValues(t *testing.T) {
	cases := []struct {
		name     string
		spec     *designmodels.WorkflowSpec
		wantPath string
		wantText string
	}{
		{
			name:     "missing required setting",
			spec:     blockSpec("email.send", designmodels.NodeKindAction, map[string]any{"to": "news@example.com"}),
			wantPath: "nodes[3].settings.subject", wantText: "required",
		},
		{
			name:     "wrong setting type",
			spec:     blockSpec("list.limit", designmodels.NodeKindTransform, map[string]any{"max": "ten"}),
			wantPath: "nodes[3].settings.max", wantText: "whole number",
		},
		{
			name: "env secret binding refused",
			spec: blockSpec("email.send", designmodels.NodeKindAction, map[string]any{
				"to": "news@example.com", "subject": "{{ $env.SECRET }}", "body": "Daily digest",
			}),
			wantPath: "nodes[3].settings.subject", wantText: "binding",
		},
		{
			name: "other braces refused",
			spec: blockSpec("email.send", designmodels.NodeKindAction, map[string]any{
				"to": "news@example.com", "subject": "{{ compose.out.subject }} {{ nope }}", "body": "Daily digest",
			}),
			wantPath: "nodes[3].settings.subject", wantText: "binding",
		},
		{
			name: "leading equals refused",
			spec: blockSpec("email.send", designmodels.NodeKindAction, map[string]any{
				"to": "news@example.com", "subject": "=1+1", "body": "Daily digest",
			}),
			wantPath: "nodes[3].settings.subject", wantText: "must not start with =",
		},
		{
			name:     "unknown block refused",
			spec:     blockSpec("no.such", designmodels.NodeKindTransform, map[string]any{"x": "y"}),
			wantPath: "nodes[3].block", wantText: "unknown block",
		},
		{
			name:     "kind mismatch refused",
			spec:     blockSpec("feed.read", designmodels.NodeKindTransform, map[string]any{"url": "https://example.com/rss"}),
			wantPath: "nodes[3].kind", wantText: "needs kind",
		},
		{
			name: "binding to unknown node refused",
			spec: blockSpec("email.send", designmodels.NodeKindAction, map[string]any{
				"to": "news@example.com", "subject": "{{ missing.out.subject }}", "body": "Daily digest",
			}),
			wantPath: "nodes[3].settings.subject", wantText: "unknown node",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(testCase.spec)
			found := false
			for _, problem := range problems {
				if problem.Path == testCase.wantPath && strings.Contains(problem.Message, testCase.wantText) {
					found = true
				}
			}
			if !found {
				t.Errorf("expected a problem at %s containing %q, got %+v", testCase.wantPath, testCase.wantText, problems)
			}
		})
	}
}

// T2: old specs without a block or settings still pass and old stubs stay available.
func TestCheckSpecKeepsOldSpecsWithoutBlocks(t *testing.T) {
	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(newMinimalValidSpec())
	if len(problems) != 0 {
		t.Fatalf("expected the old minimal spec to pass, got %+v", problems)
	}
	spec := newMinimalValidSpec()
	spec.Nodes[0].Settings = map[string]any{"url": "https://example.com"}
	if problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec); len(problems) == 0 {
		t.Error("expected settings without a block to be refused")
	}
}

// MAJOR code.custom: a saved spec with a target refuses a source language for another framework.
func TestCheckSpecRefusesCodeCustomLanguageForTargetFramework(t *testing.T) {
	spec := blockSpec("code.custom", designmodels.NodeKindTransform, map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"})
	spec.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)
	found := false
	for _, problem := range problems {
		if problem.Path == "nodes[3].settings.language" && strings.Contains(problem.Message, "language") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected code.custom language problem, got %+v", problems)
	}
}

// T2: block and settings decode from YAML and are checked before saving.
func TestCheckSpecLoadsBlockSettingsFromYAML(t *testing.T) {
	yamlText := `version: 1
id: news-email
intent: .forge/intent.yaml
trigger:
  type: schedule
  cron: "0 7 * * *"
  tz: Europe/London
nodes:
  - id: trigger
    kind: trigger
    block: trigger.schedule
    settings:
      cron: "0 7 * * *"
      tz: Europe/London
  - id: send
    kind: action
    block: email.send
    settings:
      to: news@example.com
      subject: "{{ trigger.out.run_date }}"
      body: Daily digest
edges:
  - [trigger, send]
`
	spec := loadSpecFromYAML(t, yamlText)
	if len(spec.Nodes) != 2 || spec.Nodes[1].Block != "email.send" || spec.Nodes[1].Settings["subject"] != "{{ trigger.out.run_date }}" {
		t.Fatalf("block settings did not decode: %+v", spec.Nodes)
	}
	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)
	if len(problems) != 0 {
		t.Fatalf("expected no problems from the YAML block spec, got %+v", problems)
	}
}

// Final validation: code.custom requires an explicit language in spec validation too.
func TestCheckSpecRefusesCodeCustomMissingLanguage(t *testing.T) {
	for _, settings := range []map[string]any{
		{"source": "async function body(inputs, context) { return { ok: true }; }"},
		{"source": "async function body(inputs, context) { return { ok: true }; }", "language": ""},
	} {
		spec := blockSpec("code.custom", designmodels.NodeKindTransform, settings)
		problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)
		found := false
		for _, problem := range problems {
			if problem.Path == "nodes[3].settings.language" {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing/empty code.custom language refused, got %+v", problems)
		}
	}
}
