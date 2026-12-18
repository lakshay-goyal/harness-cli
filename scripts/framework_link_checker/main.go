// Command check_framework_links checks the official links, version and check date on every framework page.
// Run it before a release; add --live to send one HEAD request per link and require an HTTP 2xx/3xx answer.
package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"harness_cli/internal/assets"
)

func main() {
	live := len(os.Args) > 1 && os.Args[1] == "--live"
	frameworks := []string{"typescript", "python", "n8n", "crewai", "langgraph", "agent-sdk"}
	failed := false
	for _, framework := range frameworks {
		links := assets.FrameworkOfficialLinks(framework)
		info, hasInfo := assets.FrameworkPageInfoOf(framework)
		if len(links) == 0 || !hasInfo || info.Version < 1 || info.CheckedOn == "" {
			fmt.Printf("%s: FAIL missing official links, version or check date\n", framework)
			failed = true
			continue
		}
		fmt.Printf("%s: %d official links, version %d, checked %s\n", framework, len(links), info.Version, info.CheckedOn)
		for _, link := range links {
			if !strings.HasPrefix(link.URL, "https://") || link.Title == "" {
				fmt.Printf("%s: FAIL bad link %q\n", framework, link.URL)
				failed = true
				continue
			}
			if live {
				if err := checkLive(link.URL); err != nil {
					fmt.Printf("%s: FAIL live check %s: %v\n", framework, link.URL, err)
					failed = true
				}
			}
		}
	}
	if failed {
		os.Exit(1)
	}
}

// checkLive sends one HEAD request with a short timeout and accepts any 2xx or 3xx answer.
func checkLive(linkURL string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Head(linkURL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return nil
}
