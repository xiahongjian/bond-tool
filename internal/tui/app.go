// Package tui 实现全屏交互界面。
package tui

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
	"bond-tool/internal/version"
)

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
	bodyHeight := m.height - 2
	if bodyHeight < 5 {
		bodyHeight = 5
	}
	header := colors.HeaderStyle.Render(fmt.Sprintf(" bond-tool v%s  │  %s  │  %s ",
		version.Version, m.deps.Distro.DisplayName(), userLabel()))
	body := m.top().View(m.width, bodyHeight)
	footer := colors.HelpStyle.Render(" " + m.top().Help())
	return header + "\n" + body + "\n" + footer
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
	case "enter":
		item := p.items[p.cursor]
		if item.open == nil {
			return p, tea.Quit
		}
		return p, navigate(item.open(p.deps))
	}
	return p, nil
}

func (p *menuPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(colors.TitleStyle.Render("请选择操作") + "\n\n")
	for i, item := range p.items {
		label := item.title
		if item.danger {
			label = colors.MenuDangerStyle.Render(label)
		} else {
			label = colors.NormalItemStyle.Render(label)
		}
		line := fmt.Sprintf("  %s  %s", label, colors.MenuDescStyle.Render(item.desc))
		if i == p.cursor {
			line = colors.HighlightStyle.Render(fmt.Sprintf(" ▸ %-12s %s", item.title, item.desc))
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (p *menuPage) Help() string {
	return "↑/↓ 或 j/k 移动    enter 进入    q 退出"
}
