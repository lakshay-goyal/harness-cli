package agentcommands

import "github.com/charmbracelet/lipgloss"

// Colours of the session screen. Ember orange is Forge's accent; the rest follow the terminal's own palette so
// the screen reads well on dark and light themes.
const (
	colorEmber     = lipgloss.Color("#E8834A")
	colorEmberDark = lipgloss.Color("#B8582A")
	colorDim       = lipgloss.Color("244")
	colorFaint     = lipgloss.Color("240")
	colorSuccess   = lipgloss.Color("#4EBA65")
	colorError     = lipgloss.Color("#FF6B80")
	colorWarning   = lipgloss.Color("#E5C07B")
	colorUserBlock = lipgloss.Color("237")
	colorText      = lipgloss.Color("252")
)

// sessionStyles are the lipgloss styles of every part of the screen, built once per session.
type sessionStyles struct {
	logo         lipgloss.Style
	title        lipgloss.Style
	dim          lipgloss.Style
	faint        lipgloss.Style
	accent       lipgloss.Style
	userPrompt   lipgloss.Style
	reasoning    lipgloss.Style
	text         lipgloss.Style
	toolName     lipgloss.Style
	bulletDone   lipgloss.Style
	bulletError  lipgloss.Style
	bulletText   lipgloss.Style
	bulletActive lipgloss.Style
	errorText    lipgloss.Style
	warningText  lipgloss.Style
	rule         lipgloss.Style
	panel        lipgloss.Style
	selected     lipgloss.Style
	bold         lipgloss.Style
}

// newSessionStyles builds the styles.
func newSessionStyles() sessionStyles {
	return sessionStyles{
		logo:         lipgloss.NewStyle().Foreground(colorEmber),
		title:        lipgloss.NewStyle().Bold(true),
		dim:          lipgloss.NewStyle().Foreground(colorDim),
		faint:        lipgloss.NewStyle().Foreground(colorFaint),
		accent:       lipgloss.NewStyle().Foreground(colorEmber),
		userPrompt:   lipgloss.NewStyle().Background(colorUserBlock).Foreground(colorText),
		reasoning:    lipgloss.NewStyle().Foreground(colorDim).Italic(true),
		text:         lipgloss.NewStyle(),
		toolName:     lipgloss.NewStyle().Bold(true),
		bulletDone:   lipgloss.NewStyle().Foreground(colorSuccess),
		bulletError:  lipgloss.NewStyle().Foreground(colorError),
		bulletText:   lipgloss.NewStyle().Foreground(colorText),
		bulletActive: lipgloss.NewStyle().Foreground(colorEmberDark),
		errorText:    lipgloss.NewStyle().Foreground(colorError),
		warningText:  lipgloss.NewStyle().Foreground(colorWarning),
		rule:         lipgloss.NewStyle().Foreground(colorFaint),
		panel:        lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorEmber).Padding(0, 1),
		selected:     lipgloss.NewStyle().Foreground(colorEmber).Bold(true),
		bold:         lipgloss.NewStyle().Bold(true),
	}
}
