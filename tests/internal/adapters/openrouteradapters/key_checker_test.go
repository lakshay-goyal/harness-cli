package openrouteradapters_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
)

const testKey = "sk-or-v1-test-key"

// newKeyServer starts a test server that records the request and answers with the given status.
func newKeyServer(t *testing.T, statusCode int, seenRequest *http.Request) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		*seenRequest = *request.Clone(request.Context())
		writer.WriteHeader(statusCode)
		_, _ = writer.Write([]byte(`{"data":{"label":"test"}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCheckKeySendsTheKeyAsABearerTokenToTheKeyEndpoint(t *testing.T) {
	var seenRequest http.Request
	server := newKeyServer(t, http.StatusOK, &seenRequest)
	checker := openrouteradapters.NewKeyChecker(server.URL)

	result, err := checker.CheckKey(context.Background(), testKey)

	if err != nil {
		t.Fatalf("CheckKey: %v", err)
	}
	if !result.Accepted || result.StatusCode != http.StatusOK {
		t.Errorf("expected an accepted key, got %+v", result)
	}
	if seenRequest.Method != http.MethodGet || seenRequest.URL.Path != "/v1/key" {
		t.Errorf("expected GET /v1/key, got %s %s", seenRequest.Method, seenRequest.URL.Path)
	}
	if seenRequest.Header.Get("Authorization") != "Bearer "+testKey {
		t.Errorf("expected the bearer token, got %q", seenRequest.Header.Get("Authorization"))
	}
}

func TestCheckKeyReportsARefusedKeyWithoutAnError(t *testing.T) {
	for _, statusCode := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		var seenRequest http.Request
		server := newKeyServer(t, statusCode, &seenRequest)
		checker := openrouteradapters.NewKeyChecker(server.URL)

		result, err := checker.CheckKey(context.Background(), testKey)

		if err != nil {
			t.Fatalf("status %d: unexpected error %v", statusCode, err)
		}
		if result.Accepted || result.StatusCode != statusCode {
			t.Errorf("status %d: expected a refused key, got %+v", statusCode, result)
		}
	}
}

func TestCheckKeyTurnsAnyOtherStatusIntoAnError(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
	}{
		{name: "rate limited", statusCode: http.StatusTooManyRequests},
		{name: "server error", statusCode: http.StatusBadGateway},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var seenRequest http.Request
			server := newKeyServer(t, testCase.statusCode, &seenRequest)
			checker := openrouteradapters.NewKeyChecker(server.URL)

			_, err := checker.CheckKey(context.Background(), testKey)

			var statusError *openrouteradapters.UnexpectedStatusError
			if !errors.As(err, &statusError) || statusError.StatusCode != testCase.statusCode {
				t.Errorf("expected UnexpectedStatusError %d, got %v", testCase.statusCode, err)
			}
		})
	}
}

func TestCheckKeyWithNoServerReturnsTheNetworkError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	address := server.URL
	server.Close()
	checker := openrouteradapters.NewKeyChecker(address)

	_, err := checker.CheckKey(context.Background(), testKey)

	if err == nil {
		t.Error("expected a network error for a closed server")
	}
}

func TestCheckKeyWithABadBaseURLReturnsAnError(t *testing.T) {
	checker := openrouteradapters.NewKeyChecker("://not a url")

	_, err := checker.CheckKey(context.Background(), testKey)

	if err == nil {
		t.Error("expected an error for a bad base URL")
	}
}

// A redirect is never followed, so the key is never sent to another server: the 302 itself is the (unexpected)
// answer, and the redirect target is never called.
func TestCheckKeyDoesNotFollowARedirect(t *testing.T) {
	targetCalls := 0
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		targetCalls++
		writer.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	redirecting := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL+"/v1/key", http.StatusFound)
	}))
	t.Cleanup(redirecting.Close)
	checker := openrouteradapters.NewKeyChecker(redirecting.URL)

	_, err := checker.CheckKey(context.Background(), testKey)

	var statusError *openrouteradapters.UnexpectedStatusError
	if !errors.As(err, &statusError) || statusError.StatusCode != http.StatusFound {
		t.Errorf("expected UnexpectedStatusError 302, got %v", err)
	}
	if targetCalls != 0 {
		t.Errorf("expected the redirect target never to be called, got %d calls", targetCalls)
	}
}

// FORGE_AGENT_API_BASE_URL can name any server, so the key only leaves this computer over https.
func TestCheckKeyRefusesPlainHTTPToAnotherComputer(t *testing.T) {
	checker := openrouteradapters.NewKeyChecker("http://openrouter.example.com/api")

	_, err := checker.CheckKey(context.Background(), testKey)

	var unsafeError *openrouteradapters.UnsafeBaseURLError
	if !errors.As(err, &unsafeError) || strings.Contains(err.Error(), testKey) {
		t.Errorf("err = %v, want UnsafeBaseURLError without the key", err)
	}
}
