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

	// MenuDescStyle 用于主菜单项右侧的一句话说明。
	MenuDescStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	// MenuDangerStyle 用于删除等危险操作。
	MenuDangerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)
	// TableHeaderStyle 是反色表头。
	TableHeaderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("231")).Background(lipgloss.Color("60")).Bold(true)
	// DiffAddStyle 标记新增行。
	DiffAddStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	// DiffDelStyle 标记删除行。
	DiffDelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	// DiffContextStyle 标记上下文行。
	DiffContextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	// HeaderStyle 用于顶部标题栏。
	HeaderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("231")).Background(lipgloss.Color("57")).Bold(true)
	// StepStyle 用于向导步骤条。
	StepStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	// MutedStyle 用于次要信息。
	MutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)
