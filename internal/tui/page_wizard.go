package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/apply"
	"bond-tool/internal/inspect"
	"bond-tool/internal/model"
	"bond-tool/internal/validate"
)

type wizStep int

const (
	wizName wizStep = iota
	wizSlaves
	wizMode
	wizAdvanced
	wizIP
	wizPreview
	wizResult
)

var wizStepNames = []string{"名称", "网口", "模式", "高级参数", "地址", "预演"}

// 高级参数行类型。
const (
	advMII = iota
	advLACP
	advHash
	advPrimary
	advUpDelay
	advDownDelay
)

type advRow struct {
	kind  int
	label string
}

type wizAppliedMsg struct {
	res apply.Result
	err error
}

type wizardPage struct {
	deps Deps
	step wizStep
	cfg  model.BondConfig

	nameInput textinput.Model

	nics     listModel
	nicReady bool

	modes listModel

	advRows    []advRow
	advCursor  int
	advMII     textinput.Model
	advUp      textinput.Model
	advDown    textinput.Model
	lacpIdx    int
	hashIdx    int
	primaryIdx int

	ipReady     bool
	ipMode      int
	ipCursor    int
	addrInput   textinput.Model
	prefixInput textinput.Model
	gwInput     textinput.Model
	dnsInput    textinput.Model

	plan          *apply.Plan
	previewLines  []string
	previewScroll int

	busy      bool
	result    *apply.Result
	resultErr error
	err       error
}

func newWizardPage(deps Deps) *wizardPage {
	cfg := model.DefaultConfig()
	w := &wizardPage{
		deps: deps,
		cfg:  cfg,
		nameInput: newInput("bond0", 15, func(s string) error {
			s = strings.TrimSpace(s)
			if s == "" {
				return nil
			}
			if err := validate.Name(s); err != nil {
				return err
			}
			return nil
		}),
		advMII:      newInput("100", 5, nil),
		advUp:       newInput("0", 5, nil),
		advDown:     newInput("0", 5, nil),
		addrInput:   newInput("192.168.1.10", 15, nil),
		prefixInput: newInput("24", 2, nil),
		gwInput:     newInput("192.168.1.1（可留空）", 15, nil),
		dnsInput:    newInput("8.8.8.8,114.114.114.114", 64, nil),
	}
	w.advMII.SetValue("100")
	w.advUp.SetValue("0")
	w.advDown.SetValue("0")
	w.prefixInput.SetValue("24")
	return w
}

func (w *wizardPage) Init() tea.Cmd {
	w.nameInput.Focus()
	return textinput.Blink
}

func (w *wizardPage) Help() string {
	switch w.step {
	case wizName:
		return "输入名称后回车；留空使用 bond0；esc 返回主菜单"
	case wizSlaves:
		return "↑/↓ 移动  空格 选择/取消  enter 确认  esc 上一步"
	case wizMode:
		return "↑/↓ 移动  enter 选择  esc 上一步"
	case wizAdvanced:
		return "↑/↓ 切换字段  ←/→ 修改选项  enter 继续  esc 上一步"
	case wizIP:
		return "↑/↓ 切换字段  ←/→ 切换地址方式  enter 生成预演  esc 上一步"
	case wizPreview:
		return "↑/↓ 滚动  a 应用  e 返回修改  q 取消"
	default:
		return "按任意键返回主菜单"
	}
}

func (w *wizardPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	if sized, ok := msg.(tea.WindowSizeMsg); ok {
		_ = sized
		return w, nil
	}

	switch m := msg.(type) {
	case wizAppliedMsg:
		w.busy = false
		w.step = wizResult
		res := m.res
		w.result = &res
		w.resultErr = m.err
		if w.deps.Store != nil && w.deps.KeepBackups > 0 {
			_, _ = w.deps.Store.Prune(w.deps.KeepBackups)
		}
		return w, nil
	case tea.KeyMsg:
		if m.String() == "ctrl+c" {
			return w, tea.Quit
		}
		return w.handleKey(m)
	}

	return w, w.forwardToInput(msg)
}

// forwardToInput 把非按键消息（光标闪烁）广播给输入框。
func (w *wizardPage) forwardToInput(msg tea.Msg) tea.Cmd {
	switch w.step {
	case wizName:
		var cmd tea.Cmd
		w.nameInput, cmd = w.nameInput.Update(msg)
		return cmd
	case wizAdvanced:
		if input := w.activeAdvInput(); input != nil {
			var cmd tea.Cmd
			*input, cmd = input.Update(msg)
			return cmd
		}
	case wizIP:
		if input := w.activeIPInput(); input != nil {
			var cmd tea.Cmd
			*input, cmd = input.Update(msg)
			return cmd
		}
	}
	return nil
}

func (w *wizardPage) handleKey(key tea.KeyMsg) (Page, tea.Cmd) {
	// 预演页与应用结果页自己处理按键。
	switch w.step {
	case wizPreview:
		return w.handlePreviewKey(key)
	case wizResult:
		if key.String() == "e" && w.resultErr != nil {
			// 失败后可直接回到预演页重新应用。
			w.step = wizPreview
			w.resultErr = nil
			w.result = nil
			return w, nil
		}
		return w, goBack()
	}

	if key.String() == "esc" {
		if w.step == wizName {
			return w, goBack()
		}
		w.prevStep()
		return w, nil
	}

	switch w.step {
	case wizName:
		if key.String() == "enter" {
			return w.confirmName()
		}
		var cmd tea.Cmd
		w.nameInput, cmd = w.nameInput.Update(key)
		return w, cmd
	case wizSlaves:
		return w.handleSlaveKey(key)
	case wizMode:
		return w.handleModeKey(key)
	case wizAdvanced:
		return w.handleAdvancedKey(key)
	case wizIP:
		return w.handleIPKey(key)
	}
	return w, nil
}

func (w *wizardPage) prevStep() {
	w.err = nil
	switch w.step {
	case wizSlaves:
		w.step = wizName
		w.nameInput.Focus()
	case wizMode:
		w.step = wizSlaves
	case wizAdvanced:
		w.step = wizMode
	case wizIP:
		w.step = wizAdvanced
		w.focusAdv()
	}
}

// 名称。

func (w *wizardPage) confirmName() (Page, tea.Cmd) {
	name := strings.TrimSpace(w.nameInput.Value())
	if name == "" {
		name = "bond0"
	}
	if err := validate.Name(name); err != nil {
		w.err = err
		return w, nil
	}
	for _, existing := range inspect.BondMasters(w.deps.Paths) {
		if existing == name {
			w.err = fmt.Errorf("Bond 接口 %s 已存在，请先删除或更换名称", name)
			return w, nil
		}
	}

	w.cfg.Name = name
	w.err = nil
	return w, w.enterSlaves()
}

func (w *wizardPage) enterSlaves() tea.Cmd {
	w.step = wizSlaves
	if w.nicReady {
		return nil
	}
	candidates, err := inspect.PhysicalCandidates(w.deps.Paths)
	if err != nil {
		w.err = err
		return nil
	}
	items := make([]listItem, 0, len(candidates))
	for _, c := range candidates {
		state := "未连接"
		if c.Up() {
			state = "已连接"
		}
		speed := "未知速率"
		if c.SpeedMbps > 0 {
			speed = fmt.Sprintf("%d Mbps", c.SpeedMbps)
		}
		driver := c.Driver
		if driver == "" {
			driver = "未知驱动"
		}
		items = append(items, listItem{
			Label: c.Name,
			Desc:  fmt.Sprintf("%s  %s  %s  %s", state, speed, driver, c.MAC),
			Check: true,
		})
	}
	w.nics = listModel{items: items}
	w.nicReady = true
	if len(items) == 0 {
		w.err = fmt.Errorf("没有找到可用物理网口，请先运行「网络诊断」排查")
	}
	return nil
}

func (w *wizardPage) handleSlaveKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch key.String() {
	case "up", "k", "shift+tab":
		w.nics.MoveUp()
	case "down", "j", "tab":
		w.nics.MoveDown()
	case " ":
		if item := w.nics.Current(); item != nil && item.Check {
			item.Selected = !item.Selected
		}
	case "enter":
		slaves := w.selectedSlaves()
		if err := validate.Slaves(slaves); err != nil {
			w.err = err
			return w, nil
		}
		w.cfg.Slaves = slaves
		w.err = nil
		w.enterMode()
	}
	return w, nil
}

func (w *wizardPage) selectedSlaves() []string {
	var out []string
	for _, item := range w.nics.items {
		if item.Selected {
			out = append(out, item.Label)
		}
	}
	return out
}

// 模式。

func (w *wizardPage) enterMode() {
	w.step = wizMode
	if len(w.modes.items) == 0 {
		for _, m := range model.Modes {
			w.modes.items = append(w.modes.items, listItem{
				Label: m.Mode.Display(),
				Desc:  m.Summary,
			})
		}
		w.modes.cursor = w.cfg.Mode.Number()
	}
}

func (w *wizardPage) handleModeKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch key.String() {
	case "up", "k":
		w.modes.MoveUp()
	case "down", "j":
		w.modes.MoveDown()
	case "enter":
		info := model.Modes[w.modes.Selected()]
		w.cfg.Mode = info.Mode
		w.cfg = w.cfg.WithModeDefaults()
		w.err = nil
		w.enterAdvanced()
	}
	return w, nil
}

// 高级参数。

func (w *wizardPage) enterAdvanced() {
	w.step = wizAdvanced
	w.buildAdvRows()

	w.lacpIdx = indexOf([]string{model.LACPSlow, model.LACPFast}, w.cfg.LACPRate)
	w.hashIdx = indexOf(model.HashPolicies, w.cfg.HashPolicy)
	w.primaryIdx = indexOf(append([]string{""}, w.cfg.Slaves...), w.cfg.Primary)
	w.advMII.SetValue(strconv.Itoa(w.cfg.MIIMonitor))
	w.advUp.SetValue(strconv.Itoa(w.cfg.UpDelay))
	w.advDown.SetValue(strconv.Itoa(w.cfg.DownDelay))
	w.advCursor = 0
	w.focusAdv()
}

func (w *wizardPage) buildAdvRows() {
	w.advRows = []advRow{{advMII, "链路检测间隔 miimon（毫秒，0 表示关闭）"}}
	if w.cfg.Mode.SupportsLACP() {
		w.advRows = append(w.advRows, advRow{advLACP, "LACP 速率"})
	}
	if w.cfg.Mode.SupportsHashPolicy() {
		w.advRows = append(w.advRows, advRow{advHash, "哈希策略 xmit_hash_policy"})
	}
	if w.cfg.Mode.SupportsPrimary() {
		w.advRows = append(w.advRows, advRow{advPrimary, "主网口 primary"})
	}
	w.advRows = append(w.advRows,
		advRow{advUpDelay, "上线延迟 updelay（毫秒）"},
		advRow{advDownDelay, "下线延迟 downdelay（毫秒）"},
	)
}

func (w *wizardPage) activeAdvInput() *textinput.Model {
	if w.advCursor < 0 || w.advCursor >= len(w.advRows) {
		return nil
	}
	switch w.advRows[w.advCursor].kind {
	case advMII:
		return &w.advMII
	case advUpDelay:
		return &w.advUp
	case advDownDelay:
		return &w.advDown
	}
	return nil
}

func (w *wizardPage) focusAdv() {
	if input := w.activeAdvInput(); input != nil {
		input.Focus()
	}
}

func (w *wizardPage) handleAdvancedKey(key tea.KeyMsg) (Page, tea.Cmd) {
	switch key.String() {
	case "up", "k":
		if w.advCursor > 0 {
			w.advCursor--
		}
		w.blurAdvExcept()
	case "down", "j":
		if w.advCursor < len(w.advRows)-1 {
			w.advCursor++
		}
		w.blurAdvExcept()
	case "left", "h":
		w.cycleAdv(-1)
	case "right", "l":
		w.cycleAdv(1)
	case "enter":
		return w.confirmAdvanced()
	default:
		if input := w.activeAdvInput(); input != nil {
			var cmd tea.Cmd
			*input, cmd = input.Update(key)
			return w, cmd
		}
	}
	return w, nil
}

func (w *wizardPage) blurAdvExcept() {
	inputs := []*textinput.Model{&w.advMII, &w.advUp, &w.advDown}
	active := w.activeAdvInput()
	for _, in := range inputs {
		if in == active {
			in.Focus()
		} else {
			in.Blur()
		}
	}
}

func (w *wizardPage) cycleAdv(delta int) {
	if w.advCursor < 0 || w.advCursor >= len(w.advRows) {
		return
	}
	switch w.advRows[w.advCursor].kind {
	case advLACP:
		w.lacpIdx = cycle(w.lacpIdx, delta, 2)
	case advHash:
		w.hashIdx = cycle(w.hashIdx, delta, len(model.HashPolicies))
	case advPrimary:
		w.primaryIdx = cycle(w.primaryIdx, delta, len(w.cfg.Slaves)+1)
	}
}

func (w *wizardPage) confirmAdvanced() (Page, tea.Cmd) {
	mii, err := strconv.Atoi(strings.TrimSpace(w.advMII.Value()))
	if err != nil {
		w.err = fmt.Errorf("链路检测间隔必须是数字")
		return w, nil
	}
	up, err := strconv.Atoi(orZero(w.advUp.Value()))
	if err != nil {
		w.err = fmt.Errorf("上线延迟必须是数字")
		return w, nil
	}
	down, err := strconv.Atoi(orZero(w.advDown.Value()))
	if err != nil {
		w.err = fmt.Errorf("下线延迟必须是数字")
		return w, nil
	}

	cfg := w.cfg.Clone()
	cfg.MIIMonitor = mii
	cfg.UpDelay = up
	cfg.DownDelay = down
	if cfg.Mode.SupportsLACP() {
		cfg.LACPRate = []string{model.LACPSlow, model.LACPFast}[w.lacpIdx]
	} else {
		cfg.LACPRate = ""
	}
	if cfg.Mode.SupportsHashPolicy() {
		cfg.HashPolicy = model.HashPolicies[w.hashIdx]
	} else {
		cfg.HashPolicy = ""
	}
	if cfg.Mode.SupportsPrimary() {
		options := append([]string{""}, cfg.Slaves...)
		cfg.Primary = options[w.primaryIdx]
	} else {
		cfg.Primary = ""
	}

	if err := validate.ModeParams(cfg); err != nil {
		w.err = err
		return w, nil
	}
	w.cfg = cfg
	w.err = nil
	w.enterIP()
	return w, nil
}

// 地址。

func (w *wizardPage) enterIP() {
	w.step = wizIP
	// 只在首次进入时初始化表单，返回上一步修改参数后再前进不会丢失已填内容。
	if w.ipReady {
		w.focusIP()
		return
	}
	w.ipReady = true
	w.ipCursor = 0
	w.ipMode = 0
	if !w.cfg.DHCP {
		w.ipMode = 1
		w.addrInput.SetValue(w.cfg.Address)
		w.prefixInput.SetValue(strconv.Itoa(w.cfg.PrefixLength))
		w.gwInput.SetValue(w.cfg.Gateway)
		w.dnsInput.SetValue(strings.Join(w.cfg.DNSServers, ","))
	}
	w.focusIP()
}

// ipRowCount 返回当前地址页的可编辑行数。
func (w *wizardPage) ipRowCount() int {
	if w.ipMode == 0 {
		return 1
	}
	return 5
}

func (w *wizardPage) activeIPInput() *textinput.Model {
	if w.ipMode == 0 {
		return nil
	}
	switch w.ipCursor {
	case 1:
		return &w.addrInput
	case 2:
		return &w.prefixInput
	case 3:
		return &w.gwInput
	case 4:
		return &w.dnsInput
	}
	return nil
}

func (w *wizardPage) focusIP() {
	inputs := []*textinput.Model{&w.addrInput, &w.prefixInput, &w.gwInput, &w.dnsInput}
	active := w.activeIPInput()
	for _, in := range inputs {
		if in == active {
			in.Focus()
		} else {
			in.Blur()
		}
	}
}

func (w *wizardPage) handleIPKey(key tea.KeyMsg) (Page, tea.Cmd) {
	rows := w.ipRowCount()
	switch key.String() {
	case "up", "k":
		if w.ipCursor > 0 {
			w.ipCursor--
		}
		w.focusIP()
	case "down", "j", "tab":
		if w.ipCursor < rows-1 {
			w.ipCursor++
		}
		w.focusIP()
	case "left", "h", "right", "l":
		if w.ipCursor == 0 {
			w.ipMode = (w.ipMode + 1) % 2
			if w.ipCursor > w.ipRowCount()-1 {
				w.ipCursor = w.ipRowCount() - 1
			}
			w.focusIP()
		}
	case "enter":
		return w.buildPreview()
	default:
		if input := w.activeIPInput(); input != nil {
			var cmd tea.Cmd
			*input, cmd = input.Update(key)
			return w, cmd
		}
	}
	return w, nil
}

func (w *wizardPage) buildPreview() (Page, tea.Cmd) {
	cfg := w.cfg.Clone()
	cfg.DHCP = w.ipMode == 0
	if cfg.DHCP {
		cfg.Address = ""
		cfg.PrefixLength = 0
		cfg.Gateway = ""
		cfg.DNSServers = nil
	} else {
		prefix, err := strconv.Atoi(strings.TrimSpace(w.prefixInput.Value()))
		if err != nil {
			w.err = fmt.Errorf("掩码长度必须是数字")
			return w, nil
		}
		cfg.Address = strings.TrimSpace(w.addrInput.Value())
		cfg.PrefixLength = prefix
		cfg.Gateway = strings.TrimSpace(w.gwInput.Value())
		cfg.DNSServers = splitList(w.dnsInput.Value())
	}

	if err := validate.Config(cfg); err != nil {
		w.err = err
		return w, nil
	}

	plan, err := apply.NewCreatePlan(w.deps.Distro, w.deps.Renderer, cfg)
	if err != nil {
		w.err = err
		return w, nil
	}
	if err := plan.BuildDiffs(w.deps.Paths); err != nil {
		w.err = err
		return w, nil
	}

	w.cfg = cfg
	w.plan = plan
	w.previewLines = nil
	for _, d := range plan.Diffs {
		w.previewLines = append(w.previewLines, renderDiff(d)...)
	}
	if len(w.previewLines) == 0 {
		w.previewLines = []string{colors.MutedStyle.Render("没有需要变更的文件")}
	}
	w.previewScroll = 0
	w.err = nil
	w.step = wizPreview
	return w, nil
}

func (w *wizardPage) handlePreviewKey(key tea.KeyMsg) (Page, tea.Cmd) {
	if w.busy {
		return w, nil
	}
	switch key.String() {
	case "up", "k":
		if w.previewScroll > 0 {
			w.previewScroll--
		}
	case "down", "j":
		if w.previewScroll < len(w.previewLines)-1 {
			w.previewScroll++
		}
	case "pgup":
		w.previewScroll -= 10
		if w.previewScroll < 0 {
			w.previewScroll = 0
		}
	case "pgdown":
		w.previewScroll += 10
		if w.previewScroll > len(w.previewLines)-1 {
			w.previewScroll = len(w.previewLines) - 1
		}
	case "a":
		if w.plan == nil {
			return w, nil
		}
		w.busy = true
		return w, w.applyCmd()
	case "e", "esc":
		// 返回地址页继续修改；表单内容保持不变。
		w.step = wizIP
		w.focusIP()
	case "q":
		return w, goBack()
	}
	return w, nil
}

func (w *wizardPage) applyCmd() tea.Cmd {
	plan := w.plan
	deps := w.deps
	return func() tea.Msg {
		res, err := apply.Execute(context.Background(), applyDeps(deps), plan, apply.Options{})
		return wizAppliedMsg{res: res, err: err}
	}
}

// View。

func (w *wizardPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(w.renderSteps())
	b.WriteString("\n\n")

	switch w.step {
	case wizName:
		b.WriteString(colors.TitleStyle.Render("Bond 名称") + "\n\n")
		b.WriteString(w.nameInput.View() + "\n\n")
		b.WriteString(colors.MutedStyle.Render("允许字母、数字、下划线、点和连字符，最长 15 个字符") + "\n")
	case wizSlaves:
		b.WriteString(colors.TitleStyle.Render("选择成员网口（至少两个）") + "\n\n")
		b.WriteString(w.nics.View(width, maxInt(height-7, 3)))
	case wizMode:
		b.WriteString(colors.TitleStyle.Render("选择 Bond 工作模式") + "\n\n")
		b.WriteString(w.modes.View(width, len(w.modes.items)))
		if info := model.Modes[w.modes.Selected()]; info.UseCase != "" {
			b.WriteString("\n" + colors.StepStyle.Render("说明: ") + colors.MutedStyle.Render(info.UseCase) + "\n")
		}
	case wizAdvanced:
		b.WriteString(colors.TitleStyle.Render("高级参数") + "\n\n")
		b.WriteString(w.renderAdvanced())
	case wizIP:
		b.WriteString(colors.TitleStyle.Render("地址配置") + "\n\n")
		b.WriteString(w.renderIP())
	case wizPreview:
		b.WriteString(colors.TitleStyle.Render("配置预演") + "\n\n")
		if w.busy {
			b.WriteString(colors.StepStyle.Render("正在写入配置并使其生效，请稍候…") + "\n")
			break
		}
		b.WriteString(renderScroll(w.previewLines, w.previewScroll, maxInt(height-8, 5)))
	case wizResult:
		b.WriteString(w.renderResult())
	}

	if w.err != nil {
		b.WriteString("\n" + renderError(w.err))
	}
	return b.String()
}

func (w *wizardPage) renderSteps() string {
	var parts []string
	for i, name := range wizStepNames {
		idx := wizStep(i)
		label := fmt.Sprintf("%d %s", i+1, name)
		switch {
		case idx == w.step:
			parts = append(parts, colors.BarStyle.Render("▌")+" "+colors.SelectedItemStyle.Render(label))
		case idx < w.step:
			parts = append(parts, colors.SuccessStyle.Render("✓ "+label))
		default:
			parts = append(parts, colors.MutedStyle.Render(label))
		}
	}
	return colors.StepStyle.Render("步骤 ") + strings.Join(parts, colors.FaintStyle.Render("  →  "))
}

func (w *wizardPage) renderAdvanced() string {
	var b strings.Builder
	for i, row := range w.advRows {
		label := row.label
		var value string
		switch row.kind {
		case advMII:
			value = w.advMII.View()
		case advLACP:
			value = "< " + []string{model.LACPSlow, model.LACPFast}[w.lacpIdx] + " >"
		case advHash:
			value = "< " + model.HashPolicies[w.hashIdx] + " >"
		case advPrimary:
			options := append([]string{"（不指定）"}, w.cfg.Slaves...)
			value = "< " + options[w.primaryIdx] + " >"
		case advUpDelay:
			value = w.advUp.View()
		case advDownDelay:
			value = w.advDown.View()
		}

		if i == w.advCursor {
			b.WriteString(colors.SelectedItemStyle.Render("▸ "+label) + "\n  " + value + "\n")
		} else {
			b.WriteString(colors.MutedStyle.Render("  "+label) + "\n  " + value + "\n")
		}
	}
	return b.String()
}

func (w *wizardPage) renderIP() string {
	var b strings.Builder
	mode := "DHCP（自动获取）"
	if w.ipMode == 1 {
		mode = "静态地址"
	}
	if w.ipCursor == 0 {
		b.WriteString(colors.SelectedItemStyle.Render("▸ 地址方式") + "\n  " + mode + "\n")
	} else {
		b.WriteString(colors.MutedStyle.Render("  地址方式") + "\n  " + mode + "\n")
	}
	if w.ipMode == 0 {
		return b.String()
	}

	rows := []struct {
		label string
		input textinput.Model
	}{
		{"IP 地址", w.addrInput},
		{"掩码长度", w.prefixInput},
		{"网关（可留空）", w.gwInput},
		{"DNS（逗号分隔，最多三个）", w.dnsInput},
	}
	for i, row := range rows {
		cursor := i + 1
		if cursor == w.ipCursor {
			b.WriteString(colors.SelectedItemStyle.Render("▸ "+row.label) + "\n  " + row.input.View() + "\n")
		} else {
			b.WriteString(colors.MutedStyle.Render("  "+row.label) + "\n  " + row.input.View() + "\n")
		}
	}
	return b.String()
}

func (w *wizardPage) renderResult() string {
	var b strings.Builder
	if w.resultErr != nil {
		b.WriteString(colors.ErrorStyle.Render("✗ 配置失败") + "\n\n")
		b.WriteString(wrapText(w.resultErr.Error(), 76) + "\n\n")
		if w.result != nil && w.result.SnapshotID != "" {
			b.WriteString(colors.MutedStyle.Render("快照 ID: "+w.result.SnapshotID) + "\n")
		}
		b.WriteString(colors.MutedStyle.Render("可按 e 返回预演页重试，或按任意键返回主菜单") + "\n")
		return b.String()
	}
	if w.result != nil && w.result.Applied {
		b.WriteString(colors.SuccessStyle.Render("✓ 配置已生效") + "\n\n")
		b.WriteString(fmt.Sprintf("Bond 名称: %s\n模式: %s\n成员口: %s\n耗时: %s\n",
			w.cfg.Name, w.cfg.Mode.String(), strings.Join(w.cfg.Slaves, ", "), w.result.Duration.Round(100_000_000)))
		if w.cfg.DHCP {
			b.WriteString("地址: DHCP\n")
		} else {
			b.WriteString(fmt.Sprintf("地址: %s  网关: %s\n", w.cfg.CIDR(), orDash(w.cfg.Gateway)))
		}
		b.WriteString("\n" + colors.MutedStyle.Render("快照 ID: "+w.result.SnapshotID) + "\n")
		if w.result.Output != "" {
			b.WriteString(colors.MutedStyle.Render("命令输出:") + "\n" + wrapText(w.result.Output, 76) + "\n")
		}
	} else if w.result != nil && w.result.SnapshotID != "" {
		b.WriteString(colors.SuccessStyle.Render("✓ 配置已写入") + "\n\n")
		b.WriteString(colors.WarningStyle.Render("已按「仅写入不生效」处理，请手工执行生效命令") + "\n")
	} else {
		b.WriteString(colors.MutedStyle.Render("操作未执行") + "\n")
	}
	b.WriteString("\n" + colors.MutedStyle.Render("按任意键返回主菜单") + "\n")
	return b.String()
}

// 工具函数。

func indexOf(list []string, value string) int {
	for i, v := range list {
		if v == value {
			return i
		}
	}
	return 0
}

func cycle(current, delta, length int) int {
	if length <= 0 {
		return 0
	}
	next := (current + delta) % length
	if next < 0 {
		next += length
	}
	return next
}

func splitList(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\t'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func orZero(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0"
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func wrapText(s string, width int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	var out []string
	for _, line := range lines {
		runes := []rune(line)
		for len(runes) > width {
			out = append(out, string(runes[:width]))
			runes = runes[width:]
		}
		out = append(out, string(runes))
	}
	return strings.Join(out, "\n")
}

// applyDeps 把界面依赖转换为执行流水线依赖。
func applyDeps(d Deps) apply.Deps {
	return apply.Deps{
		Paths:    d.Paths,
		Runner:   d.Runner,
		Store:    d.Store,
		Logger:   d.Logger,
		LockFile: d.Paths.HostLockFile(),
	}
}
