package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
)

// T5/S05-001: one design for the signed framework starts from the matched template base design, without a new
// block-plan call, and the variant prompt carries the template skeleton.
func TestSlice29OneDesignStartsWithMatchedTemplate(t *testing.T) {
	harness := newDesignTestHarness(t)
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatalf("template catalogue: %v", err)
	}
	template, found := catalogue.Template("feed-digest-email")
	if !found {
		t.Fatalf("feed-digest-email template missing")
	}
	match := &researchmodels.TemplateMatch{
		SchemaVersion: researchmodels.CurrentTemplateMatchSchemaVersion,
		TemplateID:    "feed-digest-email", Kind: researchmodels.TemplateMatchKindTemplate,
		Title: template.Tags.Title, Framework: "typescript", Version: template.Tags.Version,
		Score: 95, Strong: true, BaseDesign: template.Spec,
	}
	if err := researchrepositories.NewResearchRepository(harness.memoryStore).SaveTemplateMatch(match); err != nil {
		t.Fatalf("save template match: %v", err)
	}
	service := harness.newService()

	variants, err := service.ProposeVariants(context.Background(), 1)

	if err != nil {
		t.Fatalf("ProposeVariants from template: %v", err)
	}
	if len(variants) != 1 {
		t.Fatalf("expected one variant, got %d", len(variants))
	}
	if contextRequests := harness.coreAdapter.requestsWithKey("context"); len(contextRequests) != 0 {
		t.Errorf("expected no new block plan call when a strong template is the base design, got %d", len(contextRequests))
	}
	variantRequests := harness.coreAdapter.requestsWithKey("a")
	if len(variantRequests) == 0 {
		t.Fatalf("expected one variant fill call, got %d", len(variantRequests))
	}
	prompt := variantRequests[0].Prompt
	for _, wanted := range []string{`<data name="spec_skeleton">`, `"read_feed"`, `"send_email"`, `"News digest by email"`} {
		if !strings.Contains(prompt, wanted) {
			t.Errorf("expected the variant prompt to carry the template base design %q, got:\n%s", wanted, prompt)
		}
	}
}
