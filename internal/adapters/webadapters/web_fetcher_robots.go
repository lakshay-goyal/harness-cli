package webadapters

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"harness_cli/internal/apperrors/researcherrors"
)

// Fixed robots.txt names and markers (RFC 9309, spec S31 §4.4).
const (
	robotsFilePath       = "/robots.txt"
	robotsStarAgent      = "*"
	robotsFieldUserAgent = "user-agent"
	robotsFieldAllow     = "allow"
	robotsFieldDisallow  = "disallow"
	robotsWildcard       = "*"
	robotsEndAnchor      = "$"
	robotsCommentMarker  = "#"
	robotsByteOrderMark  = "\uFEFF"
	robotsProductToken   = "Forge"
)

// robotsRule is one allow or disallow line.
type robotsRule struct {
	allow   bool
	pattern string
}

// robotsGroup is one or more user-agent lines and the rules that follow them.
type robotsGroup struct {
	agents []string
	rules  []robotsRule
}

// robotsAnswer is what one host's robots.txt said, kept for the life of the fetcher (D07).
type robotsAnswer struct {
	disallowAll bool
	body        string
}

// RobotsAllows applies RFC 9309 to one robots.txt body for one product token and path (§4.4).
// requestPath is the path plus query, for example "/search?q=x".
func RobotsAllows(robotsBody string, productToken string, requestPath string) bool {
	if requestPath == robotsFilePath {
		return true
	}
	rules := robotsRulesFor(parseRobotsGroups(robotsBody), productToken)
	longestLength := -1
	allowed := true
	for _, rule := range rules {
		if rule.pattern == "" || !robotsPatternMatches(rule.pattern, requestPath) {
			continue
		}
		isLonger := len(rule.pattern) > longestLength
		isAllowTie := len(rule.pattern) == longestLength && rule.allow
		if isLonger || isAllowTie {
			longestLength = len(rule.pattern)
			allowed = rule.allow
		}
	}
	return allowed
}

// parseRobotsGroups reads every group of a robots.txt body. Lines before the first user-agent are ignored.
func parseRobotsGroups(robotsBody string) []robotsGroup {
	groups := []robotsGroup{}
	readingRules := false
	for _, line := range strings.Split(strings.TrimPrefix(robotsBody, robotsByteOrderMark), "\n") {
		field, value, isRuleLine := splitRobotsLine(line)
		if !isRuleLine {
			continue
		}
		if field == robotsFieldUserAgent {
			if readingRules || len(groups) == 0 {
				groups = append(groups, robotsGroup{})
				readingRules = false
			}
			lastGroup := &groups[len(groups)-1]
			lastGroup.agents = append(lastGroup.agents, strings.ToLower(value))
			continue
		}
		if (field == robotsFieldAllow || field == robotsFieldDisallow) && len(groups) > 0 {
			lastGroup := &groups[len(groups)-1]
			lastGroup.rules = append(lastGroup.rules, robotsRule{allow: field == robotsFieldAllow, pattern: value})
			readingRules = true
		}
	}
	return groups
}

// splitRobotsLine drops the comment and returns the lower-case field and the value of a "field: value" line.
func splitRobotsLine(line string) (string, string, bool) {
	withoutComment, _, _ := strings.Cut(line, robotsCommentMarker)
	field, value, hasColon := strings.Cut(strings.TrimSpace(withoutComment), ":")
	if !hasColon {
		return "", "", false
	}
	return strings.ToLower(strings.TrimSpace(field)), strings.TrimSpace(value), true
}

// robotsRulesFor merges the groups for the product token, or else the "*" groups (§4.4).
func robotsRulesFor(groups []robotsGroup, productToken string) []robotsRule {
	tokenName := strings.ToLower(productToken)
	if hasGroupNamed(groups, tokenName) {
		return rulesOfGroupsNamed(groups, tokenName)
	}
	return rulesOfGroupsNamed(groups, robotsStarAgent)
}

// rulesOfGroupsNamed returns the rules of every group that lists agentName.
func rulesOfGroupsNamed(groups []robotsGroup, agentName string) []robotsRule {
	rules := []robotsRule{}
	for _, group := range groups {
		if groupNames(group, agentName) {
			rules = append(rules, group.rules...)
		}
	}
	return rules
}

// hasGroupNamed reports whether any group lists agentName.
func hasGroupNamed(groups []robotsGroup, agentName string) bool {
	for _, group := range groups {
		if groupNames(group, agentName) {
			return true
		}
	}
	return false
}

// groupNames reports whether a group lists agentName.
func groupNames(group robotsGroup, agentName string) bool {
	for _, agent := range group.agents {
		if agent == agentName {
			return true
		}
	}
	return false
}

// robotsPatternMatches reports whether a rule pattern matches the start of the path.
// "*" matches any run of characters and a trailing "$" means the path must end there.
func robotsPatternMatches(pattern string, requestPath string) bool {
	anchoredAtEnd := strings.HasSuffix(pattern, robotsEndAnchor)
	pieces := strings.Split(strings.TrimSuffix(pattern, robotsEndAnchor), robotsWildcard)
	if !strings.HasPrefix(requestPath, pieces[0]) {
		return false
	}
	remaining := requestPath[len(pieces[0]):]
	if len(pieces) == 1 {
		return !anchoredAtEnd || remaining == ""
	}
	for _, piece := range pieces[1 : len(pieces)-1] {
		index := strings.Index(remaining, piece)
		if index < 0 {
			return false
		}
		remaining = remaining[index+len(piece):]
	}
	lastPiece := pieces[len(pieces)-1]
	if anchoredAtEnd {
		return strings.HasSuffix(remaining, lastPiece)
	}
	return strings.Contains(remaining, lastPiece)
}

// checkRobots refuses the page when the host's robots.txt disallows it (R03). The answer is fetched once per
// scheme + host + port. A network error reaching robots.txt is returned as it is, and the page is not fetched.
func (fetcher *webFetcher) checkRobots(ctx context.Context, parsedURL *url.URL, pageURL string) error {
	answer, err := fetcher.robotsAnswerFor(ctx, parsedURL)
	if err != nil {
		return err
	}
	if answer.disallowAll || !RobotsAllows(answer.body, robotsProductToken, parsedURL.RequestURI()) {
		return researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedRobotsDisallowed, "")
	}
	return nil
}

// robotsAnswerFor returns the cached robots answer for the URL's host, fetching it the first time.
func (fetcher *webFetcher) robotsAnswerFor(ctx context.Context, parsedURL *url.URL) (robotsAnswer, error) {
	siteKey := robotsSiteKey(parsedURL)
	if answer, known := fetcher.robotsAnswers[siteKey]; known {
		return answer, nil
	}
	answer, err := fetcher.fetchRobots(ctx, siteKey+robotsFilePath)
	if err != nil {
		return robotsAnswer{}, err
	}
	fetcher.robotsAnswers[siteKey] = answer
	return answer, nil
}

// robotsSiteKey is scheme://host:port with the default port filled in.
func robotsSiteKey(parsedURL *url.URL) string {
	port := parsedURL.Port()
	if port == "" && parsedURL.Scheme == schemeHTTPS {
		port = portHTTPS
	}
	if port == "" {
		port = portHTTP
	}
	host := parsedURL.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return parsedURL.Scheme + "://" + host + ":" + port
}

// fetchRobots downloads robots.txt and turns its status into an answer (§4.4): 2xx parse the first
// MaxRobotsBytes, 4xx allow all, 5xx or too many redirects disallow all.
func (fetcher *webFetcher) fetchRobots(ctx context.Context, robotsURL string) (robotsAnswer, error) {
	response, err := fetcher.send(ctx, robotsURL)
	if err != nil {
		var refusedError *researcherrors.ErrPageFetchRefused
		if errors.As(err, &refusedError) && refusedError.Reason == researcherrors.FetchRefusedTooManyRedirects {
			return robotsAnswer{disallowAll: true}, nil
		}
		return robotsAnswer{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest && response.StatusCode < http.StatusInternalServerError {
		return robotsAnswer{}, nil
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return robotsAnswer{disallowAll: true}, nil
	}
	body, _, err := readCappedBody(response, fetcher.settings.MaxRobotsBytes)
	if err != nil {
		return robotsAnswer{}, err
	}
	return robotsAnswer{body: string(body)}, nil
}
