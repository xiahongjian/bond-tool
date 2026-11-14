package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/inspect"
)

type statusPage struct {
	deps   Deps
	bonds  []inspect.Bond
	cursor int
	detail bool
	err    error
}

func newStatusPage(deps Deps) *statusPage {
	return &statusPage{deps: deps}
}

func (p *statusPage) Init() tea.Cmd {
	p.reload()
	return nil
}

func (p *statusPage) reload() {
	bonds, err := inspect.ListBonds(p.deps.Paths)
	p.bonds = bonds
	p.err = err
	if p.cursor >= len(bonds) {
		p.cursor = maxInt(len(bonds)-1, 0)
	}
}

func (p *statusPage) Help() string {
	if p.detail {
		return "↑/↓ 滚动  esc 返回列表  r 刷新  q 返回主菜单"
	}
	return "↑/↓ 移动  enter 查看详情  r 刷新  esc/q 返回主菜单"
}

func (p *statusPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	switch key.String() {
	case "ctrl+c":
		return p, tea.Quit
	case "q":
		return p, goBack()
	case "esc":
		if p.detail {
			p.detail = false
			return p, nil
		}
		return p, goBack()
	case "r":
		p.reload()
	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down", "j":
		if p.cursor < len(p.bonds)-1 {
			p.cursor++
		}
	case "enter":
		if len(p.bonds) > 0 {
			p.detail = true
		}
	}
	return p, nil
}

func (p *statusPage) View(width, height int) string {
	var b strings.Builder
	if p.err != nil {
		b.WriteString(renderError(p.err))
	}
	if len(p.bonds) == 0 {
		b.WriteString(colors.TitleStyle.Render("当前没有 Bond 接口") + "\n\n")
		b.WriteString(colors.MutedStyle.Render("可在主菜单选择「新建 Bond」创建") + "\n")
		return b.String()
	}

	if p.detail {
		return b.String() + p.renderDetail(width)
	}

	b.WriteString(colors.TitleStyle.Render("Bond 接口列表") + "\n\n")
	headers := []string{"名称", "模式", "状态", "成员口", "速率"}
	widths := []int{10, 14, 8, 24, 12}
	rows := make([][]string, 0, len(p.bonds))
	for _, bond := range p.bonds {
		status := "up"
		if !bond.Up() {
			status = "down"
		}
		speed := "-"
		for _, s := range bond.Slaves {
			if s.Up() && s.Speed != "" {
				speed = s.Speed
				break
			}
		}
		rows = append(rows, []string{
			bond.Name,
			bond.ModeName,
			status,
			fmt.Sprintf("%d/%d 正常", bond.HealthySlaves(), len(bond.Slaves)),
			speed,
		})
	}

	if width > 40 {
		b.WriteString(renderTable(headers, rows, widths, p.cursor))
		b.WriteString("\n")
		b.WriteString(colors.MutedStyle.Render("成员口: "+slaveNames(p.bonds[p.cursor].Slaves)) + "\n")
	} else {
		for i, bond := range p.bonds {
			bar := "  "
			style := colors.NormalItemStyle
			if i == p.cursor {
				bar = colors.BarStyle.Render("▌") + " "
				style = colors.SelectedItemStyle
			}
			b.WriteString(" " + bar + style.Render(fmt.Sprintf("%s %s %s", bond.Name, bond.ModeName, bond.MIIStatus)) + "\n")
		}
	}
	return b.String()
}

func (p *statusPage) renderDetail(width int) string {
	bond := p.bonds[p.cursor]
	var b strings.Builder
	b.WriteString(colors.TitleStyle.Render("Bond 详情: "+bond.Name) + "\n\n")
	b.WriteString(fmt.Sprintf("模式: %s（%s）\n", bond.ModeName, bond.Mode))
	b.WriteString(fmt.Sprintf("整体链路: %s\n", bond.MIIStatus))
	b.WriteString(fmt.Sprintf("链路检测间隔: %d ms    updelay: %d ms    downdelay: %d ms\n",
		bond.MIIPollingInterval, bond.UpDelay, bond.DownDelay))
	if bond.LACPRate != "" {
		b.WriteString(fmt.Sprintf("LACP 速率: %s\n", bond.LACPRate))
	}
	if bond.TransmitHashPolicy != "" {
		b.WriteString(fmt.Sprintf("哈希策略: %s\n", bond.TransmitHashPolicy))
	}
	b.WriteString("\n")

	headers := []string{"成员口", "链路", "速率", "双工", "故障数", "聚合器"}
	widths := []int{12, 8, 14, 8, 8, 8}
	rows := make([][]string, 0, len(bond.Slaves))
	for _, s := range bond.Slaves {
		agg := s.AggregatorID
		if agg == "" {
			agg = "-"
		}
		rows = append(rows, []string{s.Interface, s.MIIStatus, orDash(s.Speed), orDash(s.Duplex), fmt.Sprintf("%d", s.LinkFailureCount), agg})
	}
	b.WriteString(renderTable(headers, rows, widths, -1))
	return b.String()
}

func slaveNames(slaves []inspect.BondSlave) string {
	names := make([]string, 0, len(slaves))
	for _, s := range slaves {
		flag := ""
		if !s.Up() {
			flag = "!"
		}
		names = append(names, s.Interface+flag)
	}
	return strings.Join(names, ", ")
}
