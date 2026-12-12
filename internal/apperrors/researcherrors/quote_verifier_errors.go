package researcherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// The reasons a web page fetch can be refused (spec S31 §4.12).
const (
	FetchRefusedUnsupportedURL     = "unsupported_url"
	FetchRefusedBlockedAddress     = "blocked_address"
	FetchRefusedRobotsDisallowed   = "robots_disallowed"
	FetchRefusedTooLarge           = "too_large"
	FetchRefusedTooManyRedirects   = "too_many_redirects"
	FetchRefusedUnsupportedContent = "unsupported_content"
	FetchRefusedHTTPStatus         = "http_status"
)

// ErrPageFetchRefused means the web fetcher would not fetch a page, or refused what came back.
// It never reaches the CLI: the quote verifier turns it into a source outcome.
type ErrPageFetchRefused struct {
	URL    string
	Reason string // one of the FetchRefused* constants
	Detail string // for example the HTTP status code; may be empty
}

// NewErrPageFetchRefused creates an ErrPageFetchRefused.
func NewErrPageFetchRefused(pageURL string, reason string, detail string) error {
	return &ErrPageFetchRefused{URL: pageURL, Reason: reason, Detail: detail}
}

func (e *ErrPageFetchRefused) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("refused to fetch %s: %s", e.URL, e.Reason)
	}
	return fmt.Sprintf("refused to fetch %s: %s (%s)", e.URL, e.Reason, e.Detail)
}

func (e *ErrPageFetchRefused) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPageFetchRefused) ErrorCode() string { return "page_fetch_refused" }

// ErrSavingPageCache wraps a lower-level failure while writing a cached page.
type ErrSavingPageCache struct {
	URL string
	Err error
}

// NewErrSavingPageCache creates an ErrSavingPageCache.
func NewErrSavingPageCache(pageURL string, err error) error {
	return &ErrSavingPageCache{URL: pageURL, Err: err}
}

func (e *ErrSavingPageCache) Error() string {
	return fmt.Sprintf("could not save the cached page for %s: %v", e.URL, e.Err)
}

func (e *ErrSavingPageCache) Unwrap() error     { return e.Err }
func (e *ErrSavingPageCache) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingPageCache) ErrorCode() string { return "page_cache_save_failed" }

// ErrLoadingPageCache wraps a lower-level failure (other than "not found") while reading a cached page.
type ErrLoadingPageCache struct {
	URL string
	Err error
}

// NewErrLoadingPageCache creates an ErrLoadingPageCache.
func NewErrLoadingPageCache(pageURL string, err error) error {
	return &ErrLoadingPageCache{URL: pageURL, Err: err}
}

func (e *ErrLoadingPageCache) Error() string {
	return fmt.Sprintf("could not load the cached page for %s: %v", e.URL, e.Err)
}

func (e *ErrLoadingPageCache) Unwrap() error     { return e.Err }
func (e *ErrLoadingPageCache) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingPageCache) ErrorCode() string { return "page_cache_load_failed" }

// ErrQuoteVerificationAborted means quote checking stopped because the network is down (or no run id could be
// made). A failing judge no longer stops the check: it leaves claims unverified with unchecked_reason judge_error.
type ErrQuoteVerificationAborted struct {
	Reason string
	Err    error
}

// NewErrQuoteVerificationAborted creates an ErrQuoteVerificationAborted.
func NewErrQuoteVerificationAborted(reason string, err error) error {
	return &ErrQuoteVerificationAborted{Reason: reason, Err: err}
}

func (e *ErrQuoteVerificationAborted) Error() string {
	return fmt.Sprintf("quote verification stopped: %s", e.Reason)
}

func (e *ErrQuoteVerificationAborted) Unwrap() error { return e.Err }
func (e *ErrQuoteVerificationAborted) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrQuoteVerificationAborted) ErrorCode() string { return "quote_verification_aborted" }

// ErrQuoteVerificationCancelled means the run's context was cancelled or its deadline passed.
type ErrQuoteVerificationCancelled struct {
	Err error
}

// NewErrQuoteVerificationCancelled creates an ErrQuoteVerificationCancelled.
func NewErrQuoteVerificationCancelled(err error) error {
	return &ErrQuoteVerificationCancelled{Err: err}
}

func (e *ErrQuoteVerificationCancelled) Error() string {
	return fmt.Sprintf("quote verification was cancelled: %v", e.Err)
}

func (e *ErrQuoteVerificationCancelled) Unwrap() error     { return e.Err }
func (e *ErrQuoteVerificationCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrQuoteVerificationCancelled) ErrorCode() string { return "quote_verification_cancelled" }
