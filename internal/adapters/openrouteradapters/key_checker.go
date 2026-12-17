package openrouteradapters

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"harness_cli/internal/types"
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

// UnexpectedStatusError is returned when OpenRouter answers with a status that says nothing about the key.
type UnexpectedStatusError struct {
	StatusCode int
}

func (e *UnexpectedStatusError) Error() string {
	return unexpectedStatusPrefix + strconv.Itoa(e.StatusCode)
}

// UnsafeBaseURLError is returned when the key would leave this computer without https.
type UnsafeBaseURLError struct {
	BaseURL string
}

func (e *UnsafeBaseURLError) Error() string {
	return "refusing to send the API key to " + e.BaseURL + " (https, or http on this computer only)"
}

type keyChecker struct {
	apiBaseURL string
	httpClient *http.Client
}

// NewKeyChecker builds a checker that calls apiBaseURL + "/v1/key". Production passes the address of the agent
// settings (OpenRouter, or FORGE_AGENT_API_BASE_URL); tests pass the address of a local test server. Redirects are not followed, so the key is never sent anywhere else.
func NewKeyChecker(apiBaseURL string) types.KeyChecker {
	return &keyChecker{
		apiBaseURL: apiBaseURL,
		httpClient: &http.Client{
			Timeout:       keyCheckTimeout,
			CheckRedirect: refuseRedirects,
		},
	}
}

// CheckKey sends GET /v1/key with the key as a bearer token and reads only the status. Like the chat client it
// refuses an address that is neither https nor this computer.
func (checker *keyChecker) CheckKey(ctx context.Context, apiKey string) (types.KeyCheckResult, error) {
	if !isSafeChatBaseURL(checker.apiBaseURL) {
		return types.KeyCheckResult{}, &UnsafeBaseURLError{BaseURL: checker.apiBaseURL}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, checker.apiBaseURL+keyCheckPath, http.NoBody)
	if err != nil {
		return types.KeyCheckResult{}, err
	}
	request.Header.Set(AuthorizationHeader, bearerPrefix+apiKey)

	response, err := checker.httpClient.Do(request)
	if err != nil {
		return types.KeyCheckResult{}, err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(response.Body, keyCheckMaxBodyBytes)); err != nil {
		return types.KeyCheckResult{}, err
	}

	return resultForStatus(response.StatusCode)
}

// resultForStatus turns the HTTP status into a result: 200 accepted, 401 or 403 refused, anything else an error.
func resultForStatus(statusCode int) (types.KeyCheckResult, error) {
	if statusCode == http.StatusOK {
		return types.KeyCheckResult{Accepted: true, StatusCode: statusCode}, nil
	}
	if statusCode == statusUnauthorized || statusCode == statusForbidden {
		return types.KeyCheckResult{Accepted: false, StatusCode: statusCode}, nil
	}
	return types.KeyCheckResult{}, &UnexpectedStatusError{StatusCode: statusCode}
}

// refuseRedirects stops the client at the first redirect and returns that response as it is.
func refuseRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}
