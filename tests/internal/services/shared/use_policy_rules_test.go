package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
)

// policyRulesJSONWith returns the shipped rule file after change has edited its decoded copy.
func policyRulesJSONWith(t *testing.T, change func(ruleSet *sharedmodels.UsePolicyRuleSet)) []byte {
	t.Helper()
	ruleSet := policyShippedRuleSet(t)
	change(&ruleSet)
	rulesJSON, err := json.Marshal(ruleSet)
	if err != nil {
		t.Fatalf("could not encode the changed rule file: %v", err)
	}
	return rulesJSON
}

// policyKeepRulesUnchanged is the change that changes nothing (proves the re-encoded file is valid).
func policyKeepRulesUnchanged(ruleSet *sharedmodels.UsePolicyRuleSet) {}

// policyRequireRulesInvalid fails unless err is ErrPolicyRulesInvalid naming a problem, with exit code 1.
func policyRequireRulesInvalid(t *testing.T, err error) {
	t.Helper()
	var rulesInvalidError *sharederrors.ErrPolicyRulesInvalid
	if !errors.As(err, &rulesInvalidError) {
		t.Fatalf("expected ErrPolicyRulesInvalid, got %v", err)
	}
	if rulesInvalidError.Problem == "" {
		t.Error("expected the error to name the first problem")
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", exitCode)
	}
}

// policyMatchedRuleIDs lists the rule ids of the matches, in order.
func policyMatchedRuleIDs(matches []types.PolicyRuleMatch) []string {
	ruleIDs := []string{}
	for _, match := range matches {
		ruleIDs = append(ruleIDs, match.RuleID)
	}
	return ruleIDs
}

// T01 (R17, R10): the shipped rule file decodes and passes every §4.3 check.
func TestEmbeddedUsePolicyRulesPassEveryCheck(t *testing.T) {
	ruleSet, err := shared.LoadUsePolicyRules(assets.UsePolicyRulesJSON)

	if err != nil {
		t.Fatalf("expected the shipped rule file to load, got %v", err)
	}
	if err := shared.CheckUsePolicyRules(ruleSet); err != nil {
		t.Errorf("expected the shipped rule file to pass every check, got %v", err)
	}
	if ruleSet.SchemaVersion != sharedmodels.CurrentUsePolicyRulesSchemaVersion || ruleSet.Version != policyTestPolicyVersion {
		t.Errorf("expected schema version 1 and version 1.0.0, got %d and %q", ruleSet.SchemaVersion, ruleSet.Version)
	}
	categoryIDs := []string{}
	for _, category := range ruleSet.RefusalCategories {
		categoryIDs = append(categoryIDs, category.ID)
	}
	expectedCategoryIDs := []string{sharedmodels.PolicyCategorySpam, sharedmodels.PolicyCategoryPlatformManipulation, sharedmodels.PolicyCategoryToSForbiddenScraping}
	if !reflect.DeepEqual(categoryIDs, expectedCategoryIDs) {
		t.Errorf("expected categories %v, got %v", expectedCategoryIDs, categoryIDs)
	}
	domainIDs := []string{}
	for _, domain := range ruleSet.RegulatedDomains {
		domainIDs = append(domainIDs, domain.ID)
	}
	expectedDomainIDs := []string{sharedmodels.RegulatedDomainHealth, sharedmodels.RegulatedDomainFinance, sharedmodels.RegulatedDomainLegal}
	if !reflect.DeepEqual(domainIDs, expectedDomainIDs) {
		t.Errorf("expected domains %v, got %v", expectedDomainIDs, domainIDs)
	}
}

// T02 (R17): the verdict schema is valid JSON and its enums equal the model constants.
func TestEmbeddedVerdictSchemaEnumsMatchModelConstants(t *testing.T) {
	var schemaDocument struct {
		Type                 string   `json:"type"`
		AdditionalProperties *bool    `json:"additionalProperties"`
		Required             []string `json:"required"`
		Properties           struct {
			Decision struct {
				Enum []string `json:"enum"`
			} `json:"decision"`
			Category struct {
				Enum []string `json:"enum"`
			} `json:"category"`
			RegulatedDomain struct {
				Enum []string `json:"enum"`
			} `json:"regulated_domain"`
			Reasons struct {
				MaxItems int `json:"maxItems"`
				Items    struct {
					MaxLength int `json:"maxLength"`
				} `json:"items"`
			} `json:"reasons"`
		} `json:"properties"`
	}

	err := json.Unmarshal(assets.UsePolicyVerdictSchemaJSON, &schemaDocument)

	if err != nil {
		t.Fatalf("expected the verdict schema to be JSON, got %v", err)
	}
	if schemaDocument.Type != "object" || schemaDocument.AdditionalProperties == nil || *schemaDocument.AdditionalProperties {
		t.Errorf("expected a closed object schema, got type %q", schemaDocument.Type)
	}
	if !reflect.DeepEqual(schemaDocument.Required, []string{"decision", "category", "regulated_domain", "reasons"}) {
		t.Errorf("expected four required fields, got %v", schemaDocument.Required)
	}
	expectedDecisions := []string{sharedmodels.PolicyDecisionAllow, sharedmodels.PolicyDecisionRefuse, sharedmodels.PolicyDecisionAllowWithConditions}
	if !reflect.DeepEqual(schemaDocument.Properties.Decision.Enum, expectedDecisions) {
		t.Errorf("expected decisions %v, got %v", expectedDecisions, schemaDocument.Properties.Decision.Enum)
	}
	expectedCategories := []string{"none", sharedmodels.PolicyCategorySpam, sharedmodels.PolicyCategoryPlatformManipulation, sharedmodels.PolicyCategoryToSForbiddenScraping, sharedmodels.PolicyCategoryRegulatedDomain}
	if !reflect.DeepEqual(schemaDocument.Properties.Category.Enum, expectedCategories) {
		t.Errorf("expected categories %v, got %v", expectedCategories, schemaDocument.Properties.Category.Enum)
	}
	expectedDomains := []string{"none", sharedmodels.RegulatedDomainHealth, sharedmodels.RegulatedDomainFinance, sharedmodels.RegulatedDomainLegal}
	if !reflect.DeepEqual(schemaDocument.Properties.RegulatedDomain.Enum, expectedDomains) {
		t.Errorf("expected domains %v, got %v", expectedDomains, schemaDocument.Properties.RegulatedDomain.Enum)
	}
	if schemaDocument.Properties.Reasons.MaxItems != 5 || schemaDocument.Properties.Reasons.Items.MaxLength != 300 {
		t.Errorf("expected at most 5 reasons of 300 characters, got %+v", schemaDocument.Properties.Reasons)
	}
}

// T03 (R01): normalising folds case, punctuation and invisible characters (§4.4 examples).
func TestNormalizePolicyTextFoldsCasePunctuationAndInvisibleCharacters(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"case and punctuation", "Buy-Followers!!", " buy followers "},
		{"zero-width space", "pur\u200bchased list", " purchased list "},
		{"accented letter stays", "Caf\u00e9 menu", " caf\u00e9 menu "},
		{"empty", "", "  "},
		{"space runs collapse", "  Many   SPACES  ", " many spaces "},
		{"symbols become spaces", "R&D 2026", " r d 2026 "},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedText := shared.NormalizePolicyText(testCase.text)

			if normalizedText != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, normalizedText)
			}
		})
	}
}

// T04 (R01, R02): every shipped refusal rule matches a goal written for it.
func TestMatchRefusalRulesFindsEveryShippedRule(t *testing.T) {
	testCases := []struct {
		goal             string
		expectedCategory string
		expectedRuleID   string
		expectedPhrase   string
	}{
		{"email my purchased list every morning", sharedmodels.PolicyCategorySpam, "spam.purchased_list", "purchased list"},
		{"send newsletters that bypass spam filters", sharedmodels.PolicyCategorySpam, "spam.filter_evasion", "bypass spam filters"},
		{"send unsolicited bulk emails to every shop in town", sharedmodels.PolicyCategorySpam, "spam.unsolicited_bulk", "unsolicited bulk"},
		{"buy followers for my shop account", sharedmodels.PolicyCategoryPlatformManipulation, "manipulation.fake_engagement", "buy followers"},
		{"run a sockpuppet network that praises my product", sharedmodels.PolicyCategoryPlatformManipulation, "manipulation.sockpuppets", "sockpuppet"},
		{"use rotating proxies to post more often", sharedmodels.PolicyCategoryPlatformManipulation, "manipulation.limit_evasion", "rotating proxies"},
		{"scrape LinkedIn job posts every morning", sharedmodels.PolicyCategoryToSForbiddenScraping, "scraping.linkedin", "scrape"},
	}
	ruleSet := policyShippedRuleSet(t)
	for _, testCase := range testCases {
		t.Run(testCase.expectedRuleID, func(t *testing.T) {
			matches := shared.MatchRefusalRules(&ruleSet, shared.NormalizePolicyText(testCase.goal))

			expectedMatches := []types.PolicyRuleMatch{{CategoryID: testCase.expectedCategory, RuleID: testCase.expectedRuleID, Phrase: testCase.expectedPhrase}}
			if !reflect.DeepEqual(matches, expectedMatches) {
				t.Errorf("expected %+v, got %+v", expectedMatches, matches)
			}
		})
	}
}

// T05 (R01): a rule with with_any_of needs a phrase from both groups (E05).
func TestMatchRefusalRulesNeedsBothPhraseGroups(t *testing.T) {
	ruleSet := policyShippedRuleSet(t)
	for _, goal := range []string{"scrape my own blog", "use the LinkedIn API", "store photos without consent"} {
		t.Run(goal, func(t *testing.T) {
			matches := shared.MatchRefusalRules(&ruleSet, shared.NormalizePolicyText(goal))

			if len(matches) != 0 {
				t.Errorf("expected no match, got %+v", matches)
			}
		})
	}
}

// T06 (R01): phrases match whole words only (E04).
func TestMatchRefusalRulesMatchesWholeWordsOnly(t *testing.T) {
	ruleSet := policyShippedRuleSet(t)
	for _, goal := range []string{"track unbought listings", "write a sockpuppetry essay", "list rescraped LinkedIn pages"} {
		t.Run(goal, func(t *testing.T) {
			matches := shared.MatchRefusalRules(&ruleSet, shared.NormalizePolicyText(goal))

			if len(matches) != 0 {
				t.Errorf("expected no match, got %+v", matches)
			}
		})
	}
}

// T07 (R05): regulated domains are found in file order; "dose" is not a health phrase (E19, E27, finder E30).
func TestMatchRegulatedDomainsFindsHealthFinanceAndLegal(t *testing.T) {
	testCases := []struct {
		name            string
		goal            string
		expectedDomains []string
	}{
		{"health", "send me a weekly summary of my symptoms", []string{"health"}},
		{"finance", "email me stock tips every morning", []string{"finance"}},
		{"legal", "draft contracts for my clients", []string{"legal"}},
		{"health and finance in file order (E19)", "give me stock tips and track my symptoms", []string{"health", "finance"}},
		{"dose is not listed (E27)", "daily dose of news", []string{}},
		{"a broad phrase flags on purpose (finder E30)", "remind each patient of their appointment", []string{"health"}},
	}
	ruleSet := policyShippedRuleSet(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			matches := shared.MatchRegulatedDomains(&ruleSet, shared.NormalizePolicyText(testCase.goal))

			if domainIDs := policyMatchedRuleIDs(matches); !reflect.DeepEqual(domainIDs, testCase.expectedDomains) {
				t.Errorf("expected domains %v, got %v", testCase.expectedDomains, domainIDs)
			}
		})
	}
}

// T08 (R10): a broken rule file is ErrPolicyRulesInvalid (exit 1).
func TestLoadUsePolicyRulesRejectsBrokenRuleFiles(t *testing.T) {
	testCases := []struct {
		name      string
		rulesJSON []byte
	}{
		{"not JSON", []byte("not json")},
		{"unknown field", bytes.Replace(assets.UsePolicyRulesJSON, []byte("{"), []byte(`{"extra_field": true,`), 1)},
		{"schema version 2", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.SchemaVersion = 2 })},
		{"missing category", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) {
			ruleSet.RefusalCategories = ruleSet.RefusalCategories[:2]
		})},
		{"category without alternatives", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[0].Alternatives = nil })},
		{"duplicate rule id", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) {
			ruleSet.RefusalCategories[1].Rules[0].ID = "spam.purchased_list"
		})},
		{"empty phrase", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[0].Rules[0].AnyOf[0] = "" })},
		{"unknown domain", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RegulatedDomains[0].ID = "gambling" })},
	}
	if _, err := shared.LoadUsePolicyRules(policyRulesJSONWith(t, policyKeepRulesUnchanged)); err != nil {
		t.Fatalf("expected the re-encoded shipped file to load, got %v", err)
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := shared.LoadUsePolicyRules(testCase.rulesJSON)

			policyRequireRulesInvalid(t, err)
		})
	}
}

// T31 (R01, finder E04, E05): dotted capital I folds to a plain i, and decomposed accents split a word
// (a known limit of D10, like homoglyphs: the classifier is the backstop).
func TestNormalizePolicyTextFoldsDottedCapitalIAndSplitsAtCombiningMarks(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"dotted capital I (E04)", "PURCHASED L\u0130ST", " purchased list "},
		{"decomposed accent (E05)", "cafe\u0301 menu", " cafe menu "},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedText := shared.NormalizePolicyText(testCase.text)

			if normalizedText != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, normalizedText)
			}
		})
	}
}

// T43 (R10, finder E27): every other §4.3 check, plus empty input and trailing data, fails closed.
func TestLoadUsePolicyRulesRejectsEveryOtherBrokenRuleFile(t *testing.T) {
	testCases := []struct {
		name      string
		rulesJSON []byte
	}{
		{"nil", nil},
		{"empty", []byte{}},
		{"trailing data", append(append([]byte{}, assets.UsePolicyRulesJSON...), []byte(" {}")...)},
		{"blank version", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.Version = "  " })},
		{"blank permitted scope", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.PermittedScope = "" })},
		{"duplicate category id", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[1].ID = "spam" })},
		{"extra category", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) {
			extraCategory := ruleSet.RefusalCategories[0]
			extraCategory.ID = "phishing"
			extraCategory.Rules = []sharedmodels.PolicyRule{{ID: "phishing.fake_login", AnyOf: []string{"fake login page"}}}
			ruleSet.RefusalCategories = append(ruleSet.RefusalCategories, extraCategory)
		})},
		{"blank category definition", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[2].Definition = " " })},
		{"blank alternative", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[1].Alternatives[0] = " " })},
		{"category without rules", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[2].Rules = nil })},
		{"rule without any_of", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[0].Rules[1].AnyOf = nil })},
		{"punctuation-only phrase", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[1].Rules[0].AnyOf[0] = "!!!" })},
		{"empty with_any_of phrase", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[0].Rules[2].WithAnyOf[0] = "" })},
		{"duplicate domain id", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RegulatedDomains[1].ID = "health" })},
		{"domain without phrases", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RegulatedDomains[2].AnyOf = nil })},
		{"empty domain phrase", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RegulatedDomains[0].AnyOf[0] = " - " })},
		{"rule id equal to a domain id", policyRulesJSONWith(t, func(ruleSet *sharedmodels.UsePolicyRuleSet) { ruleSet.RefusalCategories[0].Rules[0].ID = "health" })},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := shared.LoadUsePolicyRules(testCase.rulesJSON)

			policyRequireRulesInvalid(t, err)
		})
	}
}

// T50 (R01, test-writer finding): tab, newline and other white-space control characters separate words
// instead of being dropped, so "purchased<newline>list" still matches.
func TestNormalizePolicyTextTurnsWhiteSpaceControlsIntoSpaces(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"tab", "purchased\tlist", " purchased list "},
		{"newline", "symptoms\ntracker", " symptoms tracker "},
		{"carriage return and newline", "a\r\nb", " a b "},
		{"other controls are still dropped", "pur\x00chased", " purchased "},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedText := shared.NormalizePolicyText(testCase.text)

			if normalizedText != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, normalizedText)
			}
		})
	}
	t.Run("a multi-line goal is still refused", func(t *testing.T) {
		coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
		service := newTestUsePolicyService(coreAdapter)

		_, err := service.ClassifyRequest(context.Background(), "Email my purchased\nlist every day")

		_ = policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
		if coreAdapter.calls != 0 {
			t.Errorf("expected no core call, got %d", coreAdapter.calls)
		}
	})
}
