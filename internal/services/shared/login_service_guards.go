package shared

import (
	"context"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// guardOpenRouterAcceptsKey asks OpenRouter about the key. A refusal is ErrOpenRouterKeyRejected; a failed check
// is ErrOpenRouterUnreachable, because then nobody knows whether the key is valid (fail closed).
func (service *loginService) guardOpenRouterAcceptsKey(ctx context.Context, apiKey string) error {
	result, err := service.keyChecker.CheckKey(ctx, apiKey)
	if err != nil {
		service.logger.Error("checking the key with OpenRouter failed", "error", err)
		return sharederrors.NewErrOpenRouterUnreachable(err)
	}
	if !result.Accepted {
		service.logger.Error("OpenRouter rejected the key", "status", result.StatusCode)
		return sharederrors.NewErrOpenRouterKeyRejected(result.StatusCode)
	}
	return nil
}

// guardSavedKeyIsNotBlank treats a credentials file without a key as "not logged in".
func (service *loginService) guardSavedKeyIsNotBlank(credentials sharedmodels.Credentials) error {
	if strings.TrimSpace(credentials.OpenRouterAPIKey) == "" {
		return sharederrors.NewErrNotLoggedIn(service.credentialsRepository.StorageLocation())
	}
	return nil
}
