package colors

import "github.com/charmbracelet/lipgloss"

var (
	TitleStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
	SelectedItemStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("82")).Bold(true)
	NormalItemStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	HighlightStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57")).Bold(true)
	ErrorStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	SuccessStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("82")).Bold(true)
	HelpStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	WarningStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	questionStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
)
