package openrouteradapters

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"
)

// OpenRouter addresses and limits of the key check.
const (
	// APIBaseURL is the OpenRouter API root. The Anthropic-compatible endpoint is APIBaseURL + "/v1/messages".
	APIBaseURL = "https://openrouter.ai/api"
	// keyCheckPath answers with the key's details, or 401 for a key OpenRouter does not know. It costs no credits.
	keyCheckPath           = "/v1/key"
	keyCheckTimeout        = 15 * time.Second
	keyCheckMaxBodyBytes   = 64 << 10
	AuthorizationHeader    = "Authorization"
	bearerPrefix           = "Bearer "
	statusUnauthorized     = http.StatusUnauthorized
	statusForbidden        = http.StatusForbidden
	unexpectedStatusPrefix = "OpenRouter answered the key check with HTTP "
)

// KeyCheckResult is what OpenRouter said about a key.
type KeyCheckResult struct {
	// Accepted is true when OpenRouter knows the key (HTTP 200).
	Accepted bool
	// StatusCode is the HTTP status OpenRouter answered with.
	StatusCode int
}

// KeyChecker asks OpenRouter whether an API key is valid.
type KeyChecker interface {
	// CheckKey returns Accepted false for a key OpenRouter refuses (401 or 403). Any other failure (no network,
	// a timeout, another status) is an error: the key's validity is then unknown.
	CheckKey(ctx context.Context, apiKey string) (KeyCheckResult, error)
}

// UnexpectedStatusError is returned when OpenRouter answers with a status that says nothing about the key.
type UnexpectedStatusError struct {
	StatusCode int
}

func (e *UnexpectedStatusError) Error() string {
	return unexpectedStatusPrefix + strconv.Itoa(e.StatusCode)
}

type keyChecker struct {
	apiBaseURL string
	httpClient *http.Client
}

// NewKeyChecker builds a checker that calls apiBaseURL + "/v1/key". Production passes APIBaseURL; tests pass
// the address of a local test server. Redirects are not followed, so the key is never sent anywhere else.
func NewKeyChecker(apiBaseURL string) KeyChecker {
	return &keyChecker{
		apiBaseURL: apiBaseURL,
		httpClient: &http.Client{
			Timeout:       keyCheckTimeout,
			CheckRedirect: refuseRedirects,
		},
	}
}

// CheckKey sends GET /v1/key with the key as a bearer token and reads only the status.
func (checker *keyChecker) CheckKey(ctx context.Context, apiKey string) (KeyCheckResult, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, checker.apiBaseURL+keyCheckPath, http.NoBody)
	if err != nil {
		return KeyCheckResult{}, err
	}
	request.Header.Set(AuthorizationHeader, bearerPrefix+apiKey)

	response, err := checker.httpClient.Do(request)
	if err != nil {
		return KeyCheckResult{}, err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(response.Body, keyCheckMaxBodyBytes)); err != nil {
		return KeyCheckResult{}, err
	}

	return resultForStatus(response.StatusCode)
}

// resultForStatus turns the HTTP status into a result: 200 accepted, 401 or 403 refused, anything else an error.
func resultForStatus(statusCode int) (KeyCheckResult, error) {
	if statusCode == http.StatusOK {
		return KeyCheckResult{Accepted: true, StatusCode: statusCode}, nil
	}
	if statusCode == statusUnauthorized || statusCode == statusForbidden {
		return KeyCheckResult{Accepted: false, StatusCode: statusCode}, nil
	}
	return KeyCheckResult{}, &UnexpectedStatusError{StatusCode: statusCode}
}

// refuseRedirects stops the client at the first redirect and returns that response as it is.
func refuseRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}
