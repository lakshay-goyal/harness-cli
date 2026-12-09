package app

import "testing"

// T27 (E29, R02, D02): newLintRules lists the DAG rule first and the bindings rule second.
func TestNewLintRulesListsTheDAGRuleThenTheBindingsRule(t *testing.T) {
	rules := newLintRules()

	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}
	if rules[0].ID() != "L0-01" || rules[1].ID() != "L0-02" {
		t.Errorf("expected rule order L0-01, L0-02, got %s, %s", rules[0].ID(), rules[1].ID())
	}
}
