package types

// OpenRouterAPIKeySource returns the user's saved OpenRouter key, or ErrNotLoggedIn. LoginService.SavedOpenRouterAPIKey
// is the production source.
type OpenRouterAPIKeySource func() (string, error)
