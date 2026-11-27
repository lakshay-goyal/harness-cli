// Package dtos holds the output shapes that commands print.
//
// A DTO is the "outbound boundary": commands never print a model directly,
// they map it to a DTO first (see the mappers package). This keeps what the
// user sees separate from how data is stored.
package dtos

// ProjectStatusDTO is what `forge init` and `forge status` show to the user.
type ProjectStatusDTO struct {
	Name      string `json:"name"`
	Goal      string `json:"goal"`
	Phase     string `json:"phase"`
	CreatedAt string `json:"created_at"`
}
