package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bond-tool/colors"
	"bond-tool/internal/apply"
)

// listItem 是通用列表项。
type listItem struct {
	Label  string
	Desc   string
	Badge  string
	Danger bool
	// Check 为 true 表示该项可多选。
	Check    bool
	Selected bool
}

// listModel 是可滚动单选/多选列表。
type listModel struct {
	items  []listItem
	cursor int
	offset int
}

func (l *listModel) MoveUp() {
	if l.cursor > 0 {
		l.cursor--
	}
}

func (l *listModel) MoveDown() {
	if l.cursor < len(l.items)-1 {
		l.cursor++
	}
}

func (l *listModel) Selected() int { return l.cursor }

func (l *listModel) Current() *listItem {
	if l.cursor < 0 || l.cursor >= len(l.items) {
		return nil
	}
	return &l.items[l.cursor]
}

// View 渲染列表，maxRows 控制可视行数并自动滚动。
func (l *listModel) View(maxRows int) string {
	if len(l.items) == 0 {
		return colors.MutedStyle.Render("  （没有可选项）")
	}
	if maxRows <= 0 {
		maxRows = len(l.items)
	}
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+maxRows {
		l.offset = l.cursor - maxRows + 1
	}
	if l.offset < 0 {
		l.offset = 0
	}

	end := l.offset + maxRows
	if end > len(l.items) {
		end = len(l.items)
	}

	var b strings.Builder
	for i := l.offset; i < end; i++ {
		item := l.items[i]
		marker := "   "
		if item.Check {
			if item.Selected {
				marker = " [✓]"
			} else {
				marker = " [ ]"
			}
		}

		text := item.Label
		if item.Badge != "" {
			text += "  " + colors.MutedStyle.Render(item.Badge)
		}
		if item.Desc != "" {
			text += "  " + colors.MenuDescStyle.Render(item.Desc)
		}

		if i == l.cursor {
			b.WriteString(colors.HighlightStyle.Render(" ▸"+marker+" "+item.Label+"  "+item.Badge) + "\n")
			continue
		}
		switch {
		case item.Danger:
			b.WriteString("  " + marker + " " + colors.MenuDangerStyle.Render(item.Label) + "\n")
		case item.Selected:
			b.WriteString("  " + marker + " " + colors.SelectedItemStyle.Render(item.Label) + "\n")
		default:
			b.WriteString("  " + marker + " " + colors.NormalItemStyle.Render(text) + "\n")
		}
	}
	if len(l.items) > maxRows {
		b.WriteString(colors.MutedStyle.Render(fmt.Sprintf("  … 共 %d 项，当前 %d/%d", len(l.items), l.cursor+1, len(l.items))) + "\n")
	}
	return b.String()
}

// newInput 创建一个统一风格的输入框。
func newInput(placeholder string, charLimit int, validate func(string) error) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.CharLimit = charLimit
	ti.Width = 36
	ti.Prompt = "› "
	ti.Validate = validate
	return ti
}

// focusOnly 让指定输入框获得焦点，其余失焦。
func focusOnly(inputs []textinput.Model, index int) {
	for i := range inputs {
		if i == index {
			inputs[i].Focus()
		} else {
			inputs[i].Blur()
		}
	}
}

// updateInputs 把消息广播给全部输入框。
func updateInputs(inputs []textinput.Model, msg tea.Msg) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(inputs))
	for i := range inputs {
		var cmd tea.Cmd
		inputs[i], cmd = inputs[i].Update(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

// renderField 渲染带标签的输入行。
func renderField(label string, input textinput.Model, focused bool) string {
	if focused {
		return colors.SelectedItemStyle.Render(label) + "\n" + input.View()
	}
	return colors.TitleStyle.Render(label) + "\n" + input.View()
}

// renderError 渲染错误提示。
func renderError(err error) string {
	if err == nil {
		return ""
	}
	return colors.ErrorStyle.Render("错误: "+err.Error()) + "\n\n"
}

// renderDiff 把一个文件的差异渲染为多行。
func renderDiff(d apply.Diff) []string {
	var lines []string
	header := fmt.Sprintf("%s  (%o)", d.Path, d.Mode)
	switch {
	case d.Delete:
		header = fmt.Sprintf("%s  （删除）", d.Path)
	case d.IsNew:
		header = fmt.Sprintf("%s  （新建，%o）", d.Path, d.Mode)
	}
	lines = append(lines, colors.TitleStyle.Render(header))

	added, removed := d.Stats()
	switch {
	case d.TooLarge:
		lines = append(lines, colors.MutedStyle.Render("  内容较大，已跳过逐行对比"))
	case d.Binary:
		lines = append(lines, colors.MutedStyle.Render("  二进制内容，已跳过逐行对比"))
	case len(d.Lines) == 0:
		lines = append(lines, colors.MutedStyle.Render("  无变化"))
	default:
		lines = append(lines, colors.MutedStyle.Render(fmt.Sprintf("  +%d  -%d", added, removed)))
		for _, l := range d.Lines {
			switch l.Kind {
			case apply.LineAdd:
				lines = append(lines, colors.DiffAddStyle.Render("  + "+l.Text))
			case apply.LineDel:
				lines = append(lines, colors.DiffDelStyle.Render("  - "+l.Text))
			default:
				lines = append(lines, colors.DiffContextStyle.Render("    "+l.Text))
			}
		}
	}
	lines = append(lines, "")
	return lines
}

// renderScroll 截取 [offset, offset+height) 的行。
func renderScroll(lines []string, offset, height int) string {
	if offset < 0 {
		offset = 0
	}
	if offset > len(lines) {
		offset = len(lines)
	}
	end := offset + height
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[offset:end], "\n")
}

// padRight 按 rune 宽度补齐空格，避免中文串导致列错位。
func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

// truncateRunes 按显示宽度截断。
func truncateRunes(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	out := []rune(s)
	for len(out) > 0 && lipgloss.Width(string(out)) > width-1 {
		out = out[:len(out)-1]
	}
	return string(out) + "…"
}

// renderTable 渲染简单表格，cursor 指定高亮行（-1 表示不高亮）。
func renderTable(headers []string, rows [][]string, widths []int, cursor int) string {
	var b strings.Builder
	var head strings.Builder
	head.WriteString("  ")
	for i, h := range headers {
		head.WriteString(" " + padRight(h, widths[i]) + " ")
	}
	b.WriteString(colors.TableHeaderStyle.Render(head.String()) + "\n")

	for rowIndex, row := range rows {
		var line strings.Builder
		marker := "  "
		if rowIndex == cursor {
			marker = "▸ "
		}
		line.WriteString(marker)
		for i, cell := range row {
			line.WriteString(" " + padRight(truncateRunes(cell, widths[i]), widths[i]) + " ")
		}
		if rowIndex == cursor {
			b.WriteString(colors.HighlightStyle.Render(line.String()) + "\n")
			continue
		}
		b.WriteString(line.String() + "\n")
	}
	return b.String()
}
