// Package colors 集中定义终端界面的配色令牌与语义化样式。
//
// 设计原则：
//   - 单一强调色（青蓝）+ 中性灰阶 + 语义色，不再出现多种互不相关的色相；
//   - 不使用整行背景块表达焦点，改用左侧色条 + 加粗主色文字；
//   - 正文与灰阶使用 AdaptiveColor，浅色终端下依然可读。
//
// 更换主题只需修改本文件。
package colors

import "github.com/charmbracelet/lipgloss"

// 调色板。深色终端取高亮值，浅色终端取加深值，保证两种背景都满足对比度。
var (
	// accent 是唯一强调色，用于标题、选中项、序号与按键名。
	accent = lipgloss.AdaptiveColor{Light: "#0E7C86", Dark: "#4EC9D7"}
	// text 是正文色。
	text = lipgloss.AdaptiveColor{Light: "#1F2328", Dark: "#D7DEE5"}
	// muted 用于说明文字、表头与元信息。
	muted = lipgloss.AdaptiveColor{Light: "#6E7781", Dark: "#7D8791"}
	// faint 只用于分隔线等装饰元素，不承载正文。
	faint = lipgloss.AdaptiveColor{Light: "#8C959F", Dark: "#5A636C"}
	// success / warning / danger 是三类状态色。
	success = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#56D364"}
	warning = lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#E3B341"}
	danger  = lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"}
	// rule 用于标题栏与表格的分隔线。
	rule = lipgloss.AdaptiveColor{Light: "#D0D7DE", Dark: "#30363D"}
)

var (
	// TitleStyle 用于页面标题、区块标题。
	TitleStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
	// AccentStyle 用于强调但非标题的片段，例如底栏按键名。
	AccentStyle = lipgloss.NewStyle().Foreground(accent)
	// HeaderStyle 用于顶部品牌行。
	HeaderStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
	// SelectedItemStyle 用于选中项与聚焦字段标签。
	SelectedItemStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
	// NormalItemStyle 用于未选中的列表项。
	NormalItemStyle = lipgloss.NewStyle().Foreground(text)
	// HighlightStyle 保留给行内高亮（无背景色）。
	HighlightStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)

	// ErrorStyle 用于错误提示。
	ErrorStyle = lipgloss.NewStyle().Foreground(danger).Bold(true)
	// SuccessStyle 用于成功提示。
	SuccessStyle = lipgloss.NewStyle().Foreground(success).Bold(true)
	// WarningStyle 用于警告与危险操作提示。
	WarningStyle = lipgloss.NewStyle().Foreground(warning).Bold(true)
	// HelpStyle 用于底栏帮助文本。
	HelpStyle = lipgloss.NewStyle().Foreground(muted)

	// MenuDescStyle 用于列表项右侧说明。
	MenuDescStyle = lipgloss.NewStyle().Foreground(muted)
	// MenuDangerStyle 用于删除等危险项（未选中时保持克制，不加粗）。
	MenuDangerStyle = lipgloss.NewStyle().Foreground(danger)
	// TableHeaderStyle 用于表头，灰阶加粗，不再反色。
	TableHeaderStyle = lipgloss.NewStyle().Foreground(muted).Bold(true)

	// DiffAddStyle 标记新增行。
	DiffAddStyle = lipgloss.NewStyle().Foreground(success)
	// DiffDelStyle 标记删除行。
	DiffDelStyle = lipgloss.NewStyle().Foreground(danger)
	// DiffContextStyle 标记 diff 上下文行。
	DiffContextStyle = lipgloss.NewStyle().Foreground(muted)

	// StepStyle 用于向导步骤条。
	StepStyle = lipgloss.NewStyle().Foreground(accent)
	// MutedStyle 用于次要信息。
	MutedStyle = lipgloss.NewStyle().Foreground(muted)
	// FaintStyle 用于装饰性元素（分隔线、未激活序号）。
	FaintStyle = lipgloss.NewStyle().Foreground(faint)
	// BarStyle 用于左侧选中色条。
	BarStyle = lipgloss.NewStyle().Foreground(accent)
	// RuleStyle 用于横线。
	RuleStyle = lipgloss.NewStyle().Foreground(rule)
)
