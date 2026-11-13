package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/model"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
)

type fakeRunner struct {
	calls []string
	fail  bool
}

func (f *fakeRunner) Run(_ context.Context, _ time.Duration, name string, args ...string) (runner.Result, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	res := runner.Result{Command: name, Args: args, Stdout: "ok"}
	if f.fail {
		res.ExitCode = 1
		return res, &runner.Error{Result: res}
	}
	return res, nil
}

// buildEnv 创建带两个物理网口的沙箱。
func buildEnv(t *testing.T) Deps {
	t.Helper()
	root := t.TempDir()
	netDir := filepath.Join(root, "sys", "class", "net")
	for _, name := range []string{"enp1s0", "enp2s0"} {
		dir := filepath.Join(netDir, name, "device")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		base := filepath.Join(netDir, name)
		for k, v := range map[string]string{
			"operstate": "up",
			"carrier":   "1",
			"speed":     "1000",
			"duplex":    "full",
			"address":   "aa:bb:cc:dd:ee:0" + name[len(name)-1:],
		} {
			if err := os.WriteFile(filepath.Join(base, k), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "etc", "netplan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "proc", "net", "bonding"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(netDir, "bonding_masters"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := distro.Paths{Root: root}
	d := distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan}
	r, err := render.New(d, paths)
	if err != nil {
		t.Fatal(err)
	}
	return Deps{
		Distro:      d,
		Paths:       paths,
		Renderer:    r,
		Store:       backup.NewStore(paths.HostBackupDir(), paths.Host, "test"),
		Runner:      &fakeRunner{},
		KeepBackups: 5,
	}
}

func key(s string) tea.KeyMsg {
	if len(s) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// drain 执行 cmd 并把返回的消息喂回模型，最多 3 层。
func drain(t *testing.T, app *appModel, cmd tea.Cmd) {
	t.Helper()
	for i := 0; i < 3 && cmd != nil; i++ {
		msg := cmd()
		if msg == nil {
			return
		}
		cmd = app.apply(msg)
	}
}

func (m *appModel) apply(msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func TestMenuNavigatesToWizard(t *testing.T) {
	deps := buildEnv(t)
	app := New(deps).(*appModel)
	app.width, app.height = 100, 30

	cmd := app.apply(key("enter"))
	drain(t, app, cmd)

	if len(app.stack) != 2 {
		t.Fatalf("应压入向导页，实际栈深 %d", len(app.stack))
	}
	if _, ok := app.stack[1].(*wizardPage); !ok {
		t.Fatalf("页面类型不符: %T", app.stack[1])
	}
}

func TestMenuQuit(t *testing.T) {
	deps := buildEnv(t)
	app := New(deps).(*appModel)
	app.width, app.height = 100, 30

	for i := 0; i < 5; i++ {
		app.apply(key("down"))
	}
	cmd := app.apply(key("enter"))
	if cmd == nil {
		t.Fatal("退出项应返回命令")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("应返回 QuitMsg，实际 %T", cmd())
	}
}

func TestWizardRejectsInvalidName(t *testing.T) {
	deps := buildEnv(t)
	w := newWizardPage(deps)
	w.nameInput.SetValue("bad name")
	if _, _ = w.confirmName(); w.err == nil {
		t.Fatal("非法名称应报错")
	}
}

func TestWizardRejectsExistingBond(t *testing.T) {
	deps := buildEnv(t)
	if err := os.WriteFile(filepath.Join(deps.Paths.Root, "sys", "class", "net", "bonding_masters"), []byte("bond0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := newWizardPage(deps)
	if _, _ = w.confirmName(); w.err == nil {
		t.Fatal("已存在的 Bond 名称应被拒绝")
	}
}

func TestWizardRequiresTwoSlaves(t *testing.T) {
	deps := buildEnv(t)
	w := newWizardPage(deps)
	w.nameInput.SetValue("bond0")
	if _, _ = w.confirmName(); w.err != nil {
		t.Fatalf("非预期错误: %v", w.err)
	}
	if w.step != wizSlaves {
		t.Fatalf("应进入网口选择，实际 %d", w.step)
	}
	if len(w.nics.items) != 2 {
		t.Fatalf("应有两个候选网口，实际 %d", len(w.nics.items))
	}

	w.nics.items[0].Selected = true
	if _, _ = w.handleSlaveKey(key("enter")); w.err == nil {
		t.Fatal("只选一个网口应报错")
	}

	w.nics.items[1].Selected = true
	if _, _ = w.handleSlaveKey(key("enter")); w.err != nil {
		t.Fatalf("两个网口应通过: %v", w.err)
	}
	if w.step != wizMode {
		t.Fatalf("应进入模式选择，实际 %d", w.step)
	}
}

func TestWizardModeAndAdvancedAndPreview(t *testing.T) {
	deps := buildEnv(t)
	w := newWizardPage(deps)
	w.cfg.Name = "bond0"
	w.cfg.Slaves = []string{"enp1s0", "enp2s0"}
	w.enterMode()

	// 选择 802.3ad（编号 4）。
	w.modes.cursor = 4
	if _, _ = w.handleModeKey(key("enter")); w.err != nil {
		t.Fatalf("进入高级参数失败: %v", w.err)
	}
	if w.step != wizAdvanced {
		t.Fatalf("应进入高级参数，实际 %d", w.step)
	}
	if w.cfg.Mode != model.Mode8023AD {
		t.Fatalf("模式不符: %s", w.cfg.Mode)
	}
	if w.cfg.LACPRate != model.LACPSlow {
		t.Errorf("802.3ad 应默认 slow，实际 %q", w.cfg.LACPRate)
	}

	if _, _ = w.confirmAdvanced(); w.err != nil {
		t.Fatalf("高级参数确认失败: %v", w.err)
	}
	if w.step != wizIP {
		t.Fatalf("应进入地址页，实际 %d", w.step)
	}

	// 切换为静态地址并填入合法值。
	w.ipMode = 1
	w.addrInput.SetValue("192.168.1.10")
	w.prefixInput.SetValue("24")
	w.gwInput.SetValue("192.168.1.1")
	w.dnsInput.SetValue("8.8.8.8,1.1.1.1")
	if _, _ = w.buildPreview(); w.err != nil {
		t.Fatalf("生成预演失败: %v", w.err)
	}
	if w.step != wizPreview {
		t.Fatalf("应进入预演，实际 %d", w.step)
	}
	if len(w.previewLines) == 0 {
		t.Fatal("预演应有内容")
	}
	joined := strings.Join(w.previewLines, "\n")
	if !strings.Contains(joined, "60-bond-bond0.yaml") {
		t.Errorf("预演应包含目标路径:\n%s", joined)
	}
}

func TestWizardPreviewRejectsCrossSubnetGateway(t *testing.T) {
	deps := buildEnv(t)
	w := newWizardPage(deps)
	w.cfg.Name = "bond0"
	w.cfg.Slaves = []string{"enp1s0", "enp2s0"}
	w.ipMode = 1
	w.addrInput.SetValue("192.168.1.10")
	w.prefixInput.SetValue("24")
	w.gwInput.SetValue("10.0.0.1")

	if _, _ = w.buildPreview(); w.err == nil {
		t.Fatal("跨网段网关应报错")
	}
	if w.step == wizPreview {
		t.Fatal("校验失败不应进入预演")
	}
}

func TestBackupPageEmpty(t *testing.T) {
	deps := buildEnv(t)
	p := newBackupPage(deps)
	p.Init()
	if len(p.manifests) != 0 {
		t.Fatalf("初始应无快照，实际 %d", len(p.manifests))
	}
	if got := p.View(80, 20); !strings.Contains(got, "暂无快照") {
		t.Fatalf("应提示暂无快照:\n%s", got)
	}
}

func TestStatusPageEmpty(t *testing.T) {
	deps := buildEnv(t)
	p := newStatusPage(deps)
	p.Init()
	if got := p.View(80, 20); !strings.Contains(got, "当前没有 Bond 接口") {
		t.Fatalf("应提示没有 Bond:\n%s", got)
	}
}

func TestDoctorPageRuns(t *testing.T) {
	deps := buildEnv(t)
	p := newDoctorPage(deps)
	cmd := p.Init()
	if cmd == nil {
		t.Fatal("应返回检查命令")
	}
	msg := cmd()
	if _, ok := msg.(doctorDoneMsg); !ok {
		t.Fatalf("消息类型不符: %T", msg)
	}
	p.Update(msg)
	if p.running {
		t.Error("检查完成后应结束运行状态")
	}
	if len(p.checks) == 0 {
		t.Fatal("应有检查结果")
	}
}

func TestDeletePageRequiresMatchingName(t *testing.T) {
	deps := buildEnv(t)
	p := newDeletePage(deps)
	p.Init()
	// 没有 Bond 时，列表为空，直接进入确认页应安全退出。
	p.prepare()
	if p.step != deleteStepSelect {
		t.Fatal("无 Bond 时不应进入确认页")
	}
}

func TestRenderScroll(t *testing.T) {
	lines := []string{"a", "b", "c", "d"}
	if got := renderScroll(lines, 0, 2); got != "a\nb" {
		t.Fatalf("renderScroll = %q", got)
	}
	if got := renderScroll(lines, 3, 5); got != "d" {
		t.Fatalf("renderScroll = %q", got)
	}
	if got := renderScroll(lines, 10, 5); got != "" {
		t.Fatalf("renderScroll = %q", got)
	}
}

func TestWrapText(t *testing.T) {
	got := wrapText("abcdefghij", 4)
	if got != "abcd\nefgh\nij" {
		t.Fatalf("wrapText = %q", got)
	}
}

func TestCycle(t *testing.T) {
	if got := cycle(0, -1, 3); got != 2 {
		t.Fatalf("cycle = %d", got)
	}
	if got := cycle(2, 1, 3); got != 0 {
		t.Fatalf("cycle = %d", got)
	}
}

func TestSplitList(t *testing.T) {
	got := splitList("8.8.8.8, 1.1.1.1; 114.114.114.114")
	if len(got) != 3 || got[0] != "8.8.8.8" || got[2] != "114.114.114.114" {
		t.Fatalf("splitList = %v", got)
	}
}

// 菜单每行必须等宽，保证中文、英文混排时光标移动不引起文字位移。
func TestMenuRowsAligned(t *testing.T) {
	deps := buildEnv(t)
	page := newMenuPage(deps)
	const width = 100

	lines := strings.Split(strings.TrimRight(page.View(width, 20), "\n"), "\n")
	if len(lines) != len(page.items)+2 {
		t.Fatalf("菜单应有 %d 行（标题+空行+%d 项），实际 %d", len(page.items)+2, len(page.items), len(lines))
	}

	for i, line := range lines[2:] {
		if got := lipgloss.Width(line); got != width {
			t.Errorf("第 %d 项宽度 %d，期望 %d：%q", i+1, got, width, line)
		}
	}
}

// 窄终端隐藏说明列后，各行仍需保持左对齐的相同前缀。
func TestMenuRowsNarrowTerminal(t *testing.T) {
	deps := buildEnv(t)
	page := newMenuPage(deps)

	lines := strings.Split(strings.TrimRight(page.View(40, 20), "\n"), "\n")
	for i, line := range lines[2:] {
		if strings.Contains(line, "选择一个或多个物理网口") {
			t.Errorf("窄终端不应渲染说明列：第 %d 行 %q", i+1, line)
		}
		if got := lipgloss.Width(line); got > 40 {
			t.Errorf("第 %d 行宽度 %d 超过终端宽度", i+1, got)
		}
	}
}

// 选中项只用一个左侧色条标记。
func TestMenuSingleSelectionBar(t *testing.T) {
	deps := buildEnv(t)
	page := newMenuPage(deps)

	view := page.View(100, 20)
	if got := strings.Count(view, "▌"); got != 1 {
		t.Fatalf("应只有一个选中色条，实际 %d", got)
	}
	if !strings.Contains(view, "▌ 1") {
		t.Errorf("首项选中时色条应与序号相邻：\n%s", view)
	}

	page.cursor = 2
	view = page.View(100, 20)
	if got := strings.Count(view, "▌"); got != 1 {
		t.Fatalf("移动后仍应只有一个色条，实际 %d", got)
	}
	if !strings.Contains(view, "▌ 3") {
		t.Errorf("第三项选中时色条应与序号相邻：\n%s", view)
	}
}

// 数字键 1-6 直达对应功能。
func TestMenuNumberShortcut(t *testing.T) {
	deps := buildEnv(t)
	app := New(deps).(*appModel)
	app.width, app.height = 100, 30

	msg := app.apply(key("3"))()
	nav, ok := msg.(navigateMsg)
	if !ok {
		t.Fatalf("应按压入页面消息，实际 %T", msg)
	}
	if _, ok := nav.page.(*deletePage); !ok {
		t.Fatalf("数字 3 应进入删除页，实际 %T", nav.page)
	}

	quit := app.apply(key("6"))()
	if _, ok := quit.(tea.QuitMsg); !ok {
		t.Fatalf("数字 6 应退出，实际 %T", quit)
	}

	// 超出条目数的数字键不应产生动作。
	if cmd := app.apply(key("9")); cmd != nil {
		t.Errorf("数字 9 无对应项，不应返回命令")
	}
}

// 界面总行数必须等于终端高度，底栏才能固定在底部。
func TestViewFitsTerminalHeight(t *testing.T) {
	deps := buildEnv(t)
	app := New(deps).(*appModel)

	for _, height := range []int{12, 24, 40} {
		app.width, app.height = 100, height
		got := app.View()
		if lines := strings.Count(got, "\n") + 1; lines != height {
			t.Errorf("height=%d 时渲染 %d 行", height, lines)
		}
	}
}

// 列表的光标行不能丢掉说明文字（旧实现只输出标题）。
func TestListKeepsDescOnCursor(t *testing.T) {
	list := &listModel{items: []listItem{
		{Label: "enp1s0", Desc: "已连接 1000 Mbps e1000", Check: true},
		{Label: "enp2s0", Desc: "未连接 未知速率 e1000", Check: true},
	}}

	lines := strings.Split(strings.TrimRight(list.View(120, 5), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("应有 2 行，实际 %d", len(lines))
	}
	if !strings.Contains(lines[0], "已连接 1000 Mbps") {
		t.Errorf("光标行丢失说明文字: %q", lines[0])
	}
	if !strings.Contains(lines[1], "未连接 未知速率") {
		t.Errorf("非光标行丢失说明文字: %q", lines[1])
	}
	if strings.Count(strings.Join(lines, "\n"), "▌") != 1 {
		t.Error("列表中应只有一个色条")
	}
}

func TestSplitHelpSegments(t *testing.T) {
	got := splitHelpSegments("↑/↓ 或 j/k 移动    enter 或 1-6 选择    q 退出")
	want := []string{"↑/↓ 或 j/k 移动", "enter 或 1-6 选择", "q 退出"}
	if len(got) != len(want) {
		t.Fatalf("分段数 %d，期望 %d：%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 段 %q，期望 %q", i, got[i], want[i])
		}
	}
}

func TestFitHeight(t *testing.T) {
	if got := fitHeight("a\nb", 4); got != "a\nb\n\n" {
		t.Fatalf("补齐结果不符: %q", got)
	}
	if got := fitHeight("a\nb\nc", 2); got != "a\nb" {
		t.Fatalf("截断结果不符: %q", got)
	}
}
