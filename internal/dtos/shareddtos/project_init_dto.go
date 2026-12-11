package shareddtos

// ProjectInitDTO is what forge init prints: the created line's fields and one ready line each for git and FORGE.md.
type ProjectInitDTO struct {
	Name           string
	Phase          string
	GitLine        string
	ForgeIndexLine string
}
