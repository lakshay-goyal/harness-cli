package assets_test

import (
	"strings"
	"testing"
	"time"

	"harness_cli/internal/assets"
)

// T1: every framework page has official links matching the S10 table, a version and a check date.
func TestSlice28FrameworkPagesHoldOfficialLinksVersionAndDate(t *testing.T) {
	expectedHosts := map[string][]string{
		"typescript": {"nodejs.org", "openrouter.ai"},
		"python":     {"docs.python.org", "openrouter.ai"},
		"n8n":        {"docs.n8n.io"},
		"crewai":     {"docs.crewai.com"},
		"langgraph":  {"langchain"},
		"agent-sdk":  {"claude.com"},
	}
	for framework, hosts := range expectedHosts {
		t.Run(framework, func(t *testing.T) {
			page := assets.FrameworkPage(framework)
			if !strings.Contains(page, "## Official links") {
				t.Fatalf("%s page misses the Official links section", framework)
			}
			links := assets.FrameworkOfficialLinks(framework)
			if len(links) == 0 {
				t.Fatalf("%s page has no parsed official links", framework)
			}
			urls := assets.FrameworkOfficialURLs(framework)
			if len(urls) != len(links) {
				t.Fatalf("expected %d urls, got %d", len(links), len(urls))
			}
			for _, host := range hosts {
				found := false
				for _, link := range links {
					if strings.HasPrefix(link.URL, "https://") && strings.Contains(strings.ToLower(link.URL), host) && link.Title != "" {
						found = true
					}
				}
				if !found {
					t.Errorf("%s page misses an https official link for %q: %+v", framework, host, links)
				}
			}
			info, ok := assets.FrameworkPageInfoOf(framework)
			if !ok || info.Version < 1 || info.CheckedOn == "" {
				t.Errorf("%s page misses version/check date, got %+v ok=%v", framework, info, ok)
			}
			if assets.FrameworkPageIsStale(framework, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("%s page is stale on its check date", framework)
			}
			if !assets.FrameworkPageIsStale(framework, time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("%s page must be stale after 90 days", framework)
			}
		})
	}
}
