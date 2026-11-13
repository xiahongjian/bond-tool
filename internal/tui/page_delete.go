package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/apply"
	"bond-tool/internal/inspect"
	"bond-tool/internal/model"
)

const (
	deleteStepSelect = iota
	deleteStepConfirm
	deleteStepResult
)

type deleteDoneMsg struct {
	res apply.Result
	err error
}

type deletePage struct {
	deps    Deps
	step    int
	bonds   []inspect.Bond
	list    listModel
	plan    *apply.Plan
	origin  string
	confirm textinput.Model
	busy    bool
	result  *apply.Result
	err     error
	actErr  error
}

func newDeletePage(deps Deps) *deletePage {
	p := &deletePage{deps: deps}
	p.confirm = newInput("输入 Bond 名称以确认", 15, nil)
	return p
}

func (p *deletePage) Init() tea.Cmd {
	p.reload()
	return nil
}

func (p *deletePage) reload() {
	bonds, err := inspect.ListBonds(p.deps.Paths)
	p.bonds = bonds
	if err != nil {
		p.err = err
		return
	}
	p.err = nil
	p.list = listModel{}
	for _, b := range bonds {
		p.list.items = append(p.list.items, listItem{
			Label:  b.Name,
			Desc:   fmt.Sprintf("%s  成员口 %d 个", b.ModeName, len(b.Slaves)),
			Danger: true,
		})
	}
}

func (p *deletePage) Help() string {
	switch p.step {
	case deleteStepConfirm:
		return "输入名称后回车确认删除，esc 取消"
	case deleteStepResult:
		return "按任意键返回主菜单"
	default:
		return "↑/↓ 移动  enter 选择  r 刷新  esc/q 返回主菜单"
	}
}

func (p *deletePage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch m := msg.(type) {
	case deleteDoneMsg:
		p.busy = false
		res := m.res
		p.result = &res
		p.actErr = m.err
		p.step = deleteStepResult
		return p, nil
	case tea.KeyMsg:
		if m.String() == "ctrl+c" {
			return p, tea.Quit
		}
		return p.handleKey(m)
	}
	return p, nil
}

func (p *deletePage) handleKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch p.step {
	case deleteStepResult:
		return p, goBack()
	case deleteStepConfirm:
		switch key.String() {
		case "esc":
			p.step = deleteStepSelect
			p.err = nil
			p.confirm.SetValue("")
			return p, nil
		case "enter":
			if strings.TrimSpace(p.confirm.Value()) != p.plan.Config.Name {
				p.err = fmt.Errorf("输入的名称与 %s 不一致", p.plan.Config.Name)
				return p, nil
			}
			p.busy = true
			p.err = nil
			return p, p.deleteCmd()
		}
		var cmd tea.Cmd
		p.confirm, cmd = p.confirm.Update(key)
		return p, cmd
	}

	switch key.String() {
	case "q", "esc":
		return p, goBack()
	case "r":
		p.reload()
	case "up", "k":
		p.list.MoveUp()
	case "down", "j":
		p.list.MoveDown()
	case "enter":
		return p, p.prepare()
	}
	return p, nil
}

func (p *deletePage) prepare() tea.Cmd {
	if p.list.Selected() >= len(p.bonds) {
		return nil
	}
	bond := p.bonds[p.list.Selected()]
	cfg := model.DefaultConfig()
	cfg.Name = bond.Name
	// 记录真实模式，便于快照清单反映删除对象的实际情况。
	if mode, err := model.ParseMode(bond.ModeName); err == nil {
		cfg.Mode = mode
	}
	for _, s := range bond.Slaves {
		cfg.Slaves = append(cfg.Slaves, s.Interface)
	}

	plan, err := apply.NewDeletePlan(p.deps.Distro, p.deps.Renderer, cfg, p.deps.Store)
	if err != nil {
		p.err = err
		return nil
	}
	if err := plan.BuildDiffs(p.deps.Paths); err != nil {
		p.err = err
		return nil
	}
	p.plan = plan
	p.origin = plan.OriginalsSnapshot
	p.step = deleteStepConfirm
	p.confirm.SetValue("")
	p.confirm.Focus()
	p.err = nil
	return nil
}

func (p *deletePage) deleteCmd() tea.Cmd {
	plan := p.plan
	deps := p.deps
	return func() tea.Msg {
		res, err := apply.Execute(context.Background(), applyDeps(deps), plan, apply.Options{})
		return deleteDoneMsg{res: res, err: err}
	}
}

func (p *deletePage) View(width, height int) string {
	var b strings.Builder
	switch p.step {
	case deleteStepConfirm:
		return b.String() + p.renderConfirm(height)
	case deleteStepResult:
		return b.String() + p.renderResult()
	}

	b.WriteString(colors.TitleStyle.Render("选择要删除的 Bond") + "\n\n")
	if p.err != nil {
		b.WriteString(renderError(p.err))
	}
	b.WriteString(p.list.View(width, maxInt(height-6, 3)))
	return b.String()
}

func (p *deletePage) renderConfirm(height int) string {
	var b strings.Builder
	bond := p.plan.Config
	b.WriteString(colors.WarningStyle.Render("即将删除 Bond: "+bond.Name) + "\n\n")
	b.WriteString(fmt.Sprintf("成员口: %s\n", strings.Join(bond.Slaves, ", ")))
	if p.origin != "" {
		b.WriteString(colors.MutedStyle.Render("成员口配置将从快照 "+p.origin+" 还原") + "\n")
	} else {
		b.WriteString(colors.WarningStyle.Render("未找到历史快照，成员口将写入中性配置（不配置地址）") + "\n")
	}
	b.WriteString("\n" + colors.TitleStyle.Render("受影响文件") + "\n")
	for _, d := range p.plan.Diffs {
		action := "还原"
		if d.Delete {
			action = "删除"
		}
		b.WriteString(fmt.Sprintf("  %s  %s\n", colors.WarningStyle.Render(action), d.Path))
	}
	b.WriteString("\n" + colors.TitleStyle.Render("请输入 Bond 名称确认") + "\n")
	b.WriteString(p.confirm.View() + "\n")
	if p.err != nil {
		b.WriteString("\n" + renderError(p.err))
	}
	if p.busy {
		b.WriteString("\n" + colors.StepStyle.Render("正在删除并应用配置，请稍候…") + "\n")
	}
	return b.String()
}

func (p *deletePage) renderResult() string {
	var b strings.Builder
	if p.actErr != nil {
		b.WriteString(colors.ErrorStyle.Render("✗ 删除失败") + "\n\n")
		b.WriteString(wrapText(p.actErr.Error(), 76) + "\n\n")
	} else {
		b.WriteString(colors.SuccessStyle.Render("✓ Bond 已删除，成员口已还原") + "\n\n")
		if p.result != nil {
			b.WriteString(colors.MutedStyle.Render("快照 ID: "+p.result.SnapshotID) + "\n")
			if p.result.Output != "" {
				b.WriteString(wrapText(p.result.Output, 76) + "\n")
			}
		}
	}
	b.WriteString("\n" + colors.MutedStyle.Render("按任意键返回主菜单") + "\n")
	return b.String()
}
