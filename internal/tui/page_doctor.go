package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/inspect"
)

type doctorDoneMsg struct {
	checks []inspect.Check
	from   *doctorPage
}

type doctorPage struct {
	deps      Deps
	checks    []inspect.Check
	running   bool
	detail    bool
	cursor    int
	scroll    int
	requested bool
}

func newDoctorPage(deps Deps) *doctorPage {
	return &doctorPage{deps: deps}
}

func (p *doctorPage) Init() tea.Cmd {
	p.running = true
	return p.runCmd()
}

func (p *doctorPage) runCmd() tea.Cmd {
	deps := p.deps
	return func() tea.Msg {
		doctor := &inspect.Doctor{Paths: deps.Paths, Distro: deps.Distro, Runner: deps.Runner}
		return doctorDoneMsg{checks: doctor.Run(context.Background())}
	}
}

func (p *doctorPage) Help() string {
	if p.detail {
		return "↑/↓ 滚动  esc 返回列表  r 重新检查  q 返回主菜单"
	}
	return "↑/↓ 移动  enter 展开建议  r 重新检查  esc/q 返回主菜单"
}

func (p *doctorPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch m := msg.(type) {
	case doctorDoneMsg:
		p.checks = m.checks
		p.running = false
		if p.cursor >= len(p.checks) {
			p.cursor = maxInt(len(p.checks)-1, 0)
		}
		return p, nil
	case tea.KeyMsg:
		if m.String() == "ctrl+c" {
			return p, tea.Quit
		}
		return p.handleKey(m)
	}
	return p, nil
}

func (p *doctorPage) handleKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch key.String() {
	case "q":
		return p, goBack()
	case "esc":
		if p.detail {
			p.detail = false
			return p, nil
		}
		return p, goBack()
	case "r":
		p.running = true
		p.detail = false
		return p, p.runCmd()
	case "up", "k":
		if p.detail {
			if p.scroll > 0 {
				p.scroll--
			}
		} else if p.cursor > 0 {
			p.cursor--
		}
	case "down", "j":
		if p.detail {
			p.scroll++
		} else if p.cursor < len(p.checks)-1 {
			p.cursor++
		}
	case "enter":
		if len(p.checks) > 0 {
			p.detail = true
			p.scroll = 0
		}
	}
	return p, nil
}

func (p *doctorPage) View(width, height int) string {
	var b strings.Builder
	if p.running {
		b.WriteString(colors.StepStyle.Render("正在检查系统环境…") + "\n")
		return b.String()
	}
	if p.detail {
		return b.String() + p.renderDetail()
	}

	b.WriteString(colors.TitleStyle.Render("系统诊断") + "\n\n")
	if len(p.checks) == 0 {
		b.WriteString(colors.MutedStyle.Render("没有检查结果，按 r 重新检查") + "\n")
		return b.String()
	}

	fail, warn := 0, 0
	for _, c := range p.checks {
		switch c.Status {
		case inspect.StatusFail:
			fail++
		case inspect.StatusWarn:
			warn++
		}
	}
	summary := fmt.Sprintf("共 %d 项：失败 %d，警告 %d", len(p.checks), fail, warn)
	if fail == 0 && warn == 0 {
		b.WriteString(colors.SuccessStyle.Render(summary) + "\n\n")
	} else if fail > 0 {
		b.WriteString(colors.ErrorStyle.Render(summary) + "\n\n")
	} else {
		b.WriteString(colors.WarningStyle.Render(summary) + "\n\n")
	}

	for i, c := range p.checks {
		marker := statusStyled(c.Status)
		prefix := "   "
		title := c.Title
		if i == p.cursor {
			prefix = " " + colors.BarStyle.Render("▌") + " "
			title = colors.SelectedItemStyle.Render(c.Title)
		}
		b.WriteString(prefix + marker + " " + title + "\n")
		b.WriteString("       " + colors.MutedStyle.Render(truncateRunes(c.Message, maxInt(width-10, 30))) + "\n")
	}
	return b.String()
}

func (p *doctorPage) renderDetail() string {
	c := p.checks[p.cursor]
	var b strings.Builder
	b.WriteString(colors.TitleStyle.Render(c.Title) + "\n\n")
	b.WriteString(fmt.Sprintf("状态: %s %s\n", statusStyled(c.Status), c.Status.Label()))
	b.WriteString(fmt.Sprintf("详情: %s\n", c.Message))
	if c.Advice != "" {
		b.WriteString("\n" + colors.WarningStyle.Render("建议:") + "\n" + wrapText(c.Advice, 76) + "\n")
	}
	b.WriteString("\n" + colors.MutedStyle.Render("esc 返回列表") + "\n")
	return b.String()
}

func statusStyled(s inspect.Status) string {
	switch s {
	case inspect.StatusPass:
		return colors.SuccessStyle.Render(s.Marker())
	case inspect.StatusWarn:
		return colors.WarningStyle.Render(s.Marker())
	case inspect.StatusFail:
		return colors.ErrorStyle.Render(s.Marker())
	default:
		return colors.MutedStyle.Render(s.Marker())
	}
}
