package assets

import (
	"embed"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FrameworkPages holds the short fixed page per framework, internal/assets/frameworks/<name>.md.
//
//go:embed frameworks/*.md
var FrameworkPages embed.FS

// FrameworkOfficialLink is one official place listed on a framework page.
type FrameworkOfficialLink struct {
	Title string
	URL   string
}

// FrameworkPageInfo is the version and check date a framework page states.
type FrameworkPageInfo struct {
	Version   int
	CheckedOn string
}

// FrameworkPage returns the page of one framework, or "" when there is none.
func FrameworkPage(framework string) string {
	content, err := FrameworkPages.ReadFile("frameworks/" + framework + ".md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content)) + "\n"
}

// frameworkLinkLine matches the "- URL — Title" lines of the Official links section.
var frameworkLinkLine = regexp.MustCompile(`^- (https://\S+) — (.+)$`)

// frameworkVersionLine matches the "Version: N · Checked: YYYY-MM-DD" line of an official links section.
var frameworkVersionLine = regexp.MustCompile(`^Version: ([0-9]+) · Checked: ([0-9]{4}-[0-9]{2}-[0-9]{2})$`)

// FrameworkOfficialLinks returns the official links of a framework page, in page order.
func FrameworkOfficialLinks(framework string) []FrameworkOfficialLink {
	links := []FrameworkOfficialLink{}
	inSection := false
	for _, line := range strings.Split(FrameworkPage(framework), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			inSection = trimmed == "## Official links"
			continue
		}
		if !inSection {
			continue
		}
		match := frameworkLinkLine.FindStringSubmatch(trimmed)
		if len(match) == 3 {
			links = append(links, FrameworkOfficialLink{Title: match[2], URL: match[1]})
		}
	}
	return links
}

// FrameworkOfficialURLs returns just the official URLs of a framework page, in page order.
func FrameworkOfficialURLs(framework string) []string {
	urls := []string{}
	for _, link := range FrameworkOfficialLinks(framework) {
		urls = append(urls, link.URL)
	}
	return urls
}

// FrameworkPageInfoOf reads the version and check date from a framework page, or false when absent.
func FrameworkPageInfoOf(framework string) (FrameworkPageInfo, bool) {
	for _, line := range strings.Split(FrameworkPage(framework), "\n") {
		match := frameworkVersionLine.FindStringSubmatch(strings.TrimSpace(line))
		if len(match) != 3 {
			continue
		}
		version, err := strconv.Atoi(match[1])
		if err != nil {
			return FrameworkPageInfo{}, false
		}
		return FrameworkPageInfo{Version: version, CheckedOn: match[2]}, true
	}
	return FrameworkPageInfo{}, false
}

// FrameworkPageIsStale reports whether a framework page was checked more than 90 days before today.
// A page with a missing or unreadable check date counts as stale, so Forge reads the official page once.
func FrameworkPageIsStale(framework string, today time.Time) bool {
	info, found := FrameworkPageInfoOf(framework)
	if !found {
		return true
	}
	checkedOn, err := time.Parse("2006-01-02", info.CheckedOn)
	if err != nil {
		return true
	}
	return today.UTC().Sub(checkedOn.UTC()) > 90*24*time.Hour
}
