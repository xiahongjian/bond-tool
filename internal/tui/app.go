// Package tui 实现全屏交互界面。
package tui

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bond-tool/colors"
	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
	"bond-tool/internal/version"
)

// headerLines 是标题栏占用的行数（品牌行 + 分隔线）。
const headerLines = 2

// Deps 是界面运行所需的依赖。
type Deps struct {
	Distro   distro.Distro
	Paths    distro.Paths
	Renderer render.Renderer
	Store    *backup.Store
	Runner   runner.Runner
	Logger   *slog.Logger
	// KeepBackups 是快照保留数量。
	KeepBackups int
}

// Page 是一个可压栈的界面页。
type Page interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (Page, tea.Cmd)
	View(width, height int) string
	Help() string
}

// navigateMsg 请求压入新页面。
type navigateMsg struct{ page Page }

// backMsg 请求返回上一页。
type backMsg struct{}

func goBack() tea.Cmd {
	return func() tea.Msg { return backMsg{} }
}

func navigate(page Page) tea.Cmd {
	return func() tea.Msg { return navigateMsg{page: page} }
}

type appModel struct {
	deps          Deps
	stack         []Page
	width, height int
}

// New 创建根模型。
func New(deps Deps) tea.Model {
	m := &appModel{deps: deps, width: 80, height: 24}
	m.stack = []Page{newMenuPage(deps)}
	return m
}

func (m *appModel) Init() tea.Cmd { return m.top().Init() }

func (m *appModel) top() Page { return m.stack[len(m.stack)-1] }

func (m *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case navigateMsg:
		m.stack = append(m.stack, msg.page)
		return m, msg.page.Init()
	case backMsg:
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	}

	top := m.top()
	next, cmd := top.Update(msg)
	m.stack[len(m.stack)-1] = next
	return m, cmd
}

func (m *appModel) View() string {
	bodyHeight := m.height - headerLines - 1
	if bodyHeight < 5 {
		bodyHeight = 5
	}

	body := fitHeight(m.top().View(m.width, bodyHeight), bodyHeight)
	footer := renderHelp(m.top().Help())
	return m.renderHeader() + "\n" + body + "\n" + footer
}

// renderHeader 渲染两行标题栏：品牌与元信息 + 一条细分隔线。
func (m *appModel) renderHeader() string {
	width := m.width
	if width < 24 {
		width = 24
	}

	brand := colors.HeaderStyle.Render("bond-tool") + " " + colors.FaintStyle.Render("v"+version.Version)
	meta := m.deps.Distro.DisplayName() + " · " + userLabel()
	right := colors.MutedStyle.Render(meta)

	gap := width - lipgloss.Width(brand) - lipgloss.Width(right) - 2
	if gap < 1 {
		// 窄终端优先保留品牌，元信息按剩余宽度截断。
		avail := width - lipgloss.Width(brand) - 3
		if avail < 6 {
			return " " + brand + "\n" + colors.RuleStyle.Render(strings.Repeat("─", width))
		}
		right = colors.MutedStyle.Render(truncateRunes(meta, avail))
		gap = 1
	}

	line1 := " " + brand + strings.Repeat(" ", gap) + right + " "
	line2 := colors.RuleStyle.Render(strings.Repeat("─", width))
	return line1 + "\n" + line2
}

// renderHelp 把帮助文本渲染为「按键主色 + 说明灰色」的形式。
// 约定：以两个及以上空格分隔条目，每个条目的首个词是按键名。
func renderHelp(text string) string {
	parts := splitHelpSegments(text)
	rendered := make([]string, 0, len(parts))
	for _, part := range parts {
		key, rest, found := strings.Cut(part, " ")
		if !found || strings.TrimSpace(rest) == "" {
			rendered = append(rendered, colors.AccentStyle.Render(key))
			continue
		}
		rendered = append(rendered, colors.AccentStyle.Render(key)+" "+colors.MutedStyle.Render(rest))
	}
	return " " + strings.Join(rendered, colors.FaintStyle.Render("  ·  "))
}

// splitHelpSegments 按连续两个以上空格切分帮助文本。
func splitHelpSegments(text string) []string {
	var (
		parts []string
		cur   strings.Builder
	)
	spaces := 0
	for _, r := range text {
		if r == ' ' {
			spaces++
			continue
		}
		switch {
		case spaces >= 2 && cur.Len() > 0:
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		case spaces == 1 && cur.Len() > 0:
			cur.WriteByte(' ')
		}
		spaces = 0
		cur.WriteRune(r)
	}
	if strings.TrimSpace(cur.String()) != "" {
		parts = append(parts, strings.TrimSpace(cur.String()))
	}
	return parts
}

// fitHeight 把渲染结果补齐或截断到指定行数，保证底栏固定在底部。
func fitHeight(s string, height int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func userLabel() string {
	if os.Geteuid() == 0 {
		return "root"
	}
	return "普通用户"
}

// 主菜单。

type menuItem struct {
	title  string
	desc   string
	danger bool
	open   func(Deps) Page
}

type menuPage struct {
	deps   Deps
	items  []menuItem
	cursor int
}

func newMenuPage(deps Deps) *menuPage {
	return &menuPage{
		deps: deps,
		items: []menuItem{
			{"新建 Bond", "选择一个或多个物理网口创建 Bond，写入前可预演 diff", false, func(d Deps) Page { return newWizardPage(d) }},
			{"查看状态", "查看现有 Bond 的模式、链路与成员口状态", false, func(d Deps) Page { return newStatusPage(d) }},
			{"删除 Bond", "移除 Bond 配置并把成员口还原为原有配置", true, func(d Deps) Page { return newDeletePage(d) }},
			{"网络诊断", "检查内核支持、网口链路、配置语法与 cloud-init 风险", false, func(d Deps) Page { return newDoctorPage(d) }},
			{"备份与回滚", "浏览历史快照并一键恢复", false, func(d Deps) Page { return newBackupPage(d) }},
			{"退出", "退出 bond-tool", false, nil},
		},
	}
}

func (p *menuPage) Init() tea.Cmd { return nil }

func (p *menuPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	switch key.String() {
	case "ctrl+c", "q":
		return p, tea.Quit
	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down", "j":
		if p.cursor < len(p.items)-1 {
			p.cursor++
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		// 数字键直达：跳转到对应项并立即进入。
		index := int(key.String()[0] - '1')
		if index < len(p.items) {
			p.cursor = index
			return p, p.open()
		}
	case "enter":
		return p, p.open()
	}
	return p, nil
}

// open 进入当前选中项。
func (p *menuPage) open() tea.Cmd {
	item := p.items[p.cursor]
	if item.open == nil {
		return tea.Quit
	}
	return navigate(item.open(p.deps))
}

func (p *menuPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(" " + colors.TitleStyle.Render("请选择操作") + "\n\n")

	titleWidth := 0
	for _, item := range p.items {
		if w := lipgloss.Width(item.title); w > titleWidth {
			titleWidth = w
		}
	}
	// 窄终端隐藏说明列，避免折行破坏布局。
	showDesc := width >= 60

	for i, item := range p.items {
		b.WriteString(renderMenuRow(i, item, i == p.cursor, titleWidth, width, showDesc))
		b.WriteString("\n")
	}
	return b.String()
}

// renderMenuRow 渲染一行菜单：色条列 + 序号列 + 定宽标题列 + 说明列。
// 无论是否选中，各列宽度都保持一致，光标移动时文字不会位移。
func renderMenuRow(index int, item menuItem, selected bool, titleWidth, width int, showDesc bool) string {
	bar := "  "
	if selected {
		bar = colors.BarStyle.Render("▌") + " "
	}

	num := colors.FaintStyle.Render(fmt.Sprintf("%d", index+1))
	if selected {
		num = colors.AccentStyle.Render(fmt.Sprintf("%d", index+1))
	}

	title := padRight(item.title, titleWidth)
	switch {
	case selected && item.danger:
		title = colors.MenuDangerStyle.Bold(true).Render(title)
	case selected:
		title = colors.SelectedItemStyle.Render(title)
	case item.danger:
		title = colors.MenuDangerStyle.Render(title)
	default:
		title = colors.NormalItemStyle.Render(title)
	}

	line := " " + bar + num + "  " + title
	if !showDesc {
		return line
	}

	descWidth := width - lipgloss.Width(line) - 2
	if descWidth < 10 {
		return line
	}
	desc := padRight(truncateRunes(item.desc, descWidth), descWidth)
	return line + "  " + colors.MenuDescStyle.Render(desc)
}

func (p *menuPage) Help() string {
	return "↑/↓ 或 j/k 移动    enter 或 1-6 选择    q 退出"
}
