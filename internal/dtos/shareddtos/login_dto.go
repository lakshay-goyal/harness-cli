package shareddtos

// LoginDTO is what `forge login` shows after a successful login. It never holds the whole key.
type LoginDTO struct {
	Provider  string `json:"provider"`   // always "OpenRouter"
	MaskedKey string `json:"masked_key"` // "sk-or-v1-…cdef"
	Model     string `json:"model"`      // the model the forge agent uses
	Framework string `json:"framework"`  // the framework saved in .forge/config.json for new workflows
}
