// Command check_framework_links checks the official links, version and check date on every framework page.
// Run it before a release; add --live to send one HEAD request per link and require an HTTP 2xx/3xx answer.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/assets"
)

func main() {
	os.Exit(run(os.Args, os.Stdout)) //nolint:forbidigo // developer script: main reports its own exit status
}

func run(args []string, out io.Writer) int {
	live := len(args) > 1 && args[1] == "--live"
	frameworks := []string{"typescript", "python", "n8n", "crewai", "langgraph", "agent-sdk"}
	failed := false
	for _, framework := range frameworks {
		if !checkFramework(context.Background(), framework, live, out) {
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

// checkFramework checks one framework page and reports whether every check passed.
func checkFramework(ctx context.Context, framework string, live bool, out io.Writer) bool {
	links := assets.FrameworkOfficialLinks(framework)
	info, hasInfo := assets.FrameworkPageInfoOf(framework)
	if len(links) == 0 || !hasInfo || info.Version < 1 || info.CheckedOn == "" {
		fmt.Fprintf(out, "%s: FAIL missing official links, version or check date\n", framework)
		return false
	}
	fmt.Fprintf(out, "%s: %d official links, version %d, checked %s\n", framework, len(links), info.Version, info.CheckedOn)
	passed := true
	for _, link := range links {
		if !checkLink(ctx, framework, link, live, out) {
			passed = false
		}
	}
	return passed
}

func checkLink(ctx context.Context, framework string, link assets.FrameworkOfficialLink, live bool, out io.Writer) bool {
	if !strings.HasPrefix(link.URL, "https://") || link.Title == "" {
		fmt.Fprintf(out, "%s: FAIL bad link %q\n", framework, link.URL)
		return false
	}
	if !live {
		return true
	}
	if err := checkLive(ctx, link.URL); err != nil {
		fmt.Fprintf(out, "%s: FAIL live check %s: %v\n", framework, link.URL, err)
		return false
	}
	return true
}

// checkLive sends one HEAD request with a short timeout and accepts any 2xx or 3xx answer.
func checkLive(ctx context.Context, linkURL string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, linkURL, http.NoBody)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return errors.New("HTTP " + strconv.Itoa(response.StatusCode))
	}
	return nil
}
