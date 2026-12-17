package assets

import (
	"embed"
	"strings"
)

// FrameworkPages holds the short fixed page per framework, internal/assets/frameworks/<name>.md.
//
//go:embed frameworks/*.md
var FrameworkPages embed.FS

// FrameworkPage returns the page of one framework, or "" when there is none.
func FrameworkPage(framework string) string {
	content, err := FrameworkPages.ReadFile("frameworks/" + framework + ".md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content)) + "\n"
}
