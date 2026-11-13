package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/apply"
	"bond-tool/internal/backup"
)

const (
	backupStepList = iota
	backupStepDetail
	backupStepConfirm
	backupStepResult
)

type restoreDoneMsg struct {
	id       string
	restored []string
	err      error
}

type backupPage struct {
	deps      Deps
	step      int
	manifests []backup.Manifest
	cursor    int
	confirm   textinput.Model
	busy      bool
	err       error
	resultMsg string
}

func newBackupPage(deps Deps) *backupPage {
	p := &backupPage{deps: deps}
	p.confirm = newInput("输入 yes 确认恢复", 8, nil)
	return p
}

func (p *backupPage) Init() tea.Cmd {
	p.reload()
	return nil
}

func (p *backupPage) reload() {
	list, err := p.deps.Store.List()
	p.manifests = list
	p.err = err
	if p.cursor >= len(list) {
		p.cursor = maxInt(len(list)-1, 0)
	}
}

func (p *backupPage) Help() string {
	switch p.step {
	case backupStepDetail:
		return "↑/↓ 切换快照  r 恢复  esc 返回列表  q 返回主菜单"
	case backupStepConfirm:
		return "输入 yes 后回车恢复，esc 取消"
	case backupStepResult:
		return "按任意键返回列表"
	default:
		return "↑/↓ 移动  enter 查看清单  r 刷新  esc/q 返回主菜单"
	}
}

func (p *backupPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch m := msg.(type) {
	case restoreDoneMsg:
		p.busy = false
		p.step = backupStepResult
		if m.err != nil {
			p.err = m.err
			p.resultMsg = "恢复失败"
		} else {
			p.err = nil
			p.resultMsg = fmt.Sprintf("已恢复 %d 个文件，快照 %s", len(m.restored), m.id)
			p.reload()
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

func (p *backupPage) handleKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch p.step {
	case backupStepResult:
		if key.String() == "esc" {
			return p, goBack()
		}
		p.step = backupStepList
		return p, nil
	case backupStepConfirm:
		switch key.String() {
		case "esc":
			p.step = backupStepDetail
			p.confirm.SetValue("")
			return p, nil
		case "enter":
			if strings.ToLower(strings.TrimSpace(p.confirm.Value())) != "yes" {
				p.err = fmt.Errorf("请输入 yes 以确认恢复")
				return p, nil
			}
			p.busy = true
			p.err = nil
			return p, p.restoreCmd(p.current().ID)
		}
		var cmd tea.Cmd
		p.confirm, cmd = p.confirm.Update(key)
		return p, cmd
	}

	switch key.String() {
	case "q":
		return p, goBack()
	case "esc":
		if p.step == backupStepDetail {
			p.step = backupStepList
			return p, nil
		}
		return p, goBack()
	case "r":
		if p.step == backupStepDetail {
			p.step = backupStepConfirm
			p.confirm.SetValue("")
			p.confirm.Focus()
			return p, nil
		}
		p.reload()
	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down", "j":
		if p.cursor < len(p.manifests)-1 {
			p.cursor++
		}
	case "enter":
		if len(p.manifests) > 0 {
			p.step = backupStepDetail
		}
	}
	return p, nil
}

func (p *backupPage) current() backup.Manifest {
	if p.cursor >= len(p.manifests) {
		return backup.Manifest{}
	}
	return p.manifests[p.cursor]
}

func (p *backupPage) restoreCmd(id string) tea.Cmd {
	deps := p.deps
	return func() tea.Msg {
		// 与 apply / delete 共用同一把锁。
		unlock, err := apply.AcquireLock(deps.Paths.HostLockFile())
		if err != nil {
			return restoreDoneMsg{id: id, err: err}
		}
		defer unlock()

		restored, err := deps.Store.Restore(id)
		if err != nil {
			return restoreDoneMsg{id: id, err: err}
		}
		if deps.Runner != nil {
			for _, cmd := range deps.Renderer.ApplyCmds() {
				if len(cmd) == 0 {
					continue
				}
				if _, runErr := deps.Runner.Run(context.Background(), 90*time.Second, cmd[0], cmd[1:]...); runErr != nil {
					return restoreDoneMsg{id: id, restored: restored, err: fmt.Errorf("文件已恢复，但重新加载配置失败: %w", runErr)}
				}
			}
		}
		return restoreDoneMsg{id: id, restored: restored}
	}
}

func (p *backupPage) View(width, height int) string {
	var b strings.Builder
	switch p.step {
	case backupStepDetail:
		return b.String() + p.renderDetail()
	case backupStepConfirm:
		return b.String() + p.renderConfirm()
	case backupStepResult:
		return b.String() + p.renderResult()
	}

	b.WriteString(colors.TitleStyle.Render("配置快照（按时间倒序）") + "\n\n")
	if p.err != nil {
		b.WriteString(renderError(p.err))
	}
	if len(p.manifests) == 0 {
		b.WriteString(colors.MutedStyle.Render("暂无快照，执行一次配置变更后会自动生成") + "\n")
		return b.String()
	}

	maxRows := maxInt(height-6, 3)
	start := 0
	if p.cursor >= maxRows {
		start = p.cursor - maxRows + 1
	}
	end := minInt(start+maxRows, len(p.manifests))
	for i := start; i < end; i++ {
		m := p.manifests[i]
		head := fmt.Sprintf("%s  %s  %s  %s",
			m.CreatedAt.Format("2006-01-02 15:04:05"),
			padRight(m.Operation, 8),
			padRight(m.BondName, 10),
			padRight(m.Mode, 12))
		result := resultLabel(m.Result)
		if i == p.cursor {
			b.WriteString(" " + colors.BarStyle.Render("▌") + " " + colors.SelectedItemStyle.Render(head) + "  " + result + "\n")
		} else {
			b.WriteString("   " + colors.MutedStyle.Render(head) + "  " + result + "\n")
		}
	}
	return b.String()
}

func (p *backupPage) renderDetail() string {
	m := p.current()
	var b strings.Builder
	b.WriteString(colors.TitleStyle.Render("快照 "+m.ID) + "\n\n")
	b.WriteString(fmt.Sprintf("时间: %s\n", m.CreatedAt.Format("2006-01-02 15:04:05")))
	b.WriteString(fmt.Sprintf("系统: %s\n操作: %s\nBond: %s\n模式: %s\n结果: %s\n",
		m.Distro, m.Operation, m.BondName, orDash(m.Mode), resultLabel(m.Result)))
	b.WriteString("\n" + colors.TitleStyle.Render("文件清单") + "\n")
	for _, f := range m.Files {
		state := "新增"
		if f.Existed {
			state = "已存在"
		}
		b.WriteString(fmt.Sprintf("  [%s] %s\n", state, f.Path))
	}
	if m.Output != "" {
		b.WriteString("\n" + colors.MutedStyle.Render("命令输出:") + "\n" + wrapText(m.Output, 76) + "\n")
	}
	b.WriteString("\n" + colors.WarningStyle.Render("按 r 恢复该快照") + "\n")
	return b.String()
}

func (p *backupPage) renderConfirm() string {
	m := p.current()
	var b strings.Builder
	b.WriteString(colors.WarningStyle.Render("即将恢复快照 "+m.ID) + "\n\n")
	b.WriteString("该操作会覆盖当前配置文件，并重新加载网络配置。\n\n")
	b.WriteString(p.confirm.View() + "\n")
	if p.err != nil {
		b.WriteString("\n" + renderError(p.err))
	}
	if p.busy {
		b.WriteString("\n" + colors.StepStyle.Render("正在恢复…") + "\n")
	}
	return b.String()
}

func (p *backupPage) renderResult() string {
	var b strings.Builder
	if p.err != nil {
		b.WriteString(colors.ErrorStyle.Render("✗ "+p.resultMsg) + "\n\n")
		b.WriteString(wrapText(p.err.Error(), 76) + "\n")
	} else {
		b.WriteString(colors.SuccessStyle.Render("✓ "+p.resultMsg) + "\n")
	}
	b.WriteString("\n" + colors.MutedStyle.Render("按任意键返回列表") + "\n")
	return b.String()
}

func resultLabel(s string) string {
	switch s {
	case backup.ResultSuccess:
		return colors.SuccessStyle.Render("成功")
	case backup.ResultRolledBack, "rolled_back_apply_failed":
		return colors.WarningStyle.Render("已回滚")
	case "rollback_failed":
		return colors.ErrorStyle.Render("回滚失败")
	case backup.ResultRunning:
		return colors.StepStyle.Render("进行中")
	default:
		return colors.MutedStyle.Render(orDash(s))
	}
}
