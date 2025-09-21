package internal

import (
	"bond-tool/colors"
	"errors"
	"fmt"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

type Step int

const (
	StepInputBondName Step = iota
	StepChooseNetInterfaces
	StepChooseStaticIp
	StepInputStaticCfg
	StepConfig
)

type Model struct {
	err           error           // 错误
	step          Step            // 命令阶段
	bondNameInput textinput.Model // bond网口名称input
	ifNames       []string        // 所有物理网口名称
	selected      []bool          // 记录着所有物理网口的选中状态
	cursor        int             // 现着物理网口时游标索引

	ifUsingStaticIpInput  textinput.Model // 是否使用静态IP
	staticIpCfgInputs     []formItem      // 静态ip相关配置
	staticIpCfgFormCursor int             // 将他ip相关配置表单的当前行索引，从0开始

	keyMsgHandlers map[Step]keyMsgHandler
	renders        map[Step]render
}

type bondIfCfg struct {
	BondName      string
	UsingStaticIp bool
	IP            string
	PrefixLength  int
	Gateway       string
	DNS           string
}

type formItem struct {
	label string
	input textinput.Model
}

type keyMsgHandler func(m *Model, msg tea.Msg) (tea.Model, tea.Cmd)
type render func(m *Model) string

func InitialModel() Model {
	keyMsgHandlers := map[Step]keyMsgHandler{
		StepInputBondName:       handleMsg4StepInputBondName,
		StepChooseNetInterfaces: handleMsg4StepChooseNetInterfaces,
		StepChooseStaticIp:      handleMsg4StepChooseStaticIp,
		StepInputStaticCfg:      handleMsg4StepInputStaticCfg,
		StepConfig:              handleMsg4StepConfig,
	}

	renders := map[Step]render{
		StepInputBondName:       renderStepInputBondName,
		StepChooseNetInterfaces: renderStepChooseNetInterfaces,
		StepConfig:              renderStepConfig,
		StepChooseStaticIp:      renderStepChooseStaticIp,
		StepInputStaticCfg:      renderStepInputStaticCfg,
	}

	return Model{
		step:                 StepInputBondName,
		bondNameInput:        newBondNameInput(),
		ifUsingStaticIpInput: newIfUsingStaticIpInput(),
		staticIpCfgInputs: []formItem{
			{"请输入IP ", newIpInput()},
			{"请输入子网掩码长度 ", newSbNetPrefixLenInput()},
			{"请输入网关IP ", newGatewayInput()},
			{"请输入DNS ", newDnsInput()},
		},
		staticIpCfgFormCursor: 0,
		cursor:                0,

		keyMsgHandlers: keyMsgHandlers,
		renders:        renders,
	}
}

func (m Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	handler, oK := m.keyMsgHandlers[m.step]
	if oK {
		return handler(&m, msg)
	}
	return m, nil
}

func (m Model) View() string {
	render, ok := m.renders[m.step]
	if ok {
		return render(&m)
	}
	return colors.ErrorStyle.Render("unknown step")
}

func (m *Model) nextIface() {
	m.cursor = (m.cursor + 1) % len(m.ifNames)
}

func (m *Model) prevIface() {
	m.cursor--
	if m.cursor < 0 {
		m.cursor = len(m.ifNames) - 1
	}
}

func (m *Model) nextStaticIpCfgInput() {
	m.staticIpCfgFormCursor = (m.staticIpCfgFormCursor + 1) % len(m.staticIpCfgInputs)
}

func (m *Model) prevStaticIpCfgInput() {
	m.staticIpCfgFormCursor--
	if m.staticIpCfgFormCursor < 0 {
		m.staticIpCfgFormCursor = len(m.staticIpCfgInputs) - 1
	}
}

func (m *Model) nextStep(step Step) {
	m.err = nil
	m.step = step
}

// 验证 Bond 名称是否合法
func isValidBondName(name string) bool {
	// 允许字母、数字、下划线和连字符
	match, _ := regexp.MatchString("^[a-zA-Z0-9_-]+$", name)
	return match && len(name) > 0
}

// 验证 IP 地址是否合法
func isValidIP(ip string) bool {
	return net.ParseIP(ip) != nil
}

// 验证子网掩码长度是否合法
func isValidNetmask(netmask string) bool {
	value, err := strconv.Atoi(netmask)
	if err != nil {
		return false
	}
	return value >= 0 && value <= 32
}

func newBondNameInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "bond0"
	ti.Focus()
	ti.CharLimit = 10
	ti.Width = 20
	ti.Validate = func(s string) error {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil // 允许空值，使用默认名称
		}
		return If(!isValidBondName(s), errors.New("bond口名称只允许包含字母、数字、下划线和连字符"), nil)
	}
	return ti
}

func newIfUsingStaticIpInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "y"
	ti.CharLimit = 1
	ti.Width = 5
	ti.Validate = func(s string) error {
		return If(s != "y" && s != "Y" && s != "n" && s != "N", errors.New("请输入 y 或 N"), nil)
	}
	return ti
}

func newIpInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "192.168.1.1"
	ti.CharLimit = 16
	ti.Width = 20
	ti.Validate = func(s string) error {
		v := strings.TrimSpace(s)
		return If(v != "" && !isValidIP(v), errors.New("请输入有效的 IP 地址"), nil)
	}
	return ti
}

func newSbNetPrefixLenInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "24"
	ti.CharLimit = 2
	ti.Width = 5
	ti.Validate = func(s string) error {
		v := strings.TrimSpace(s)
		return If(v != "" && !isValidNetmask(s), errors.New("子网掩码长度必须是 0-32 之前的数字"), nil)
	}
	return ti
}

func newGatewayInput() textinput.Model {
	ti := textinput.New()
	ti.CharLimit = 15
	ti.Width = 20
	ti.Validate = func(s string) error {
		v := strings.TrimSpace(s)
		// 网关可以为空，表示不配置网关
		return If(v != "" && !isValidIP(v), errors.New("请输入有效的网关地址"), nil)
	}
	return ti
}

func newDnsInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "114.114.114.114"
	ti.CharLimit = 16
	ti.Width = 20
	ti.Validate = func(s string) error {
		v := strings.TrimSpace(s)
		return If(v != "" && !isValidIP(v), errors.New("请输入有效的 IP 地址"), nil)
	}
	return ti
}

func If[T any](predicate bool, v1 T, v2 T) T {
	if predicate {
		return v1
	}
	return v2
}

func handleMsg4StepConfig(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.KeyMsg:
		return m, tea.Quit
	case tea.WindowSizeMsg:
		// do nothing
	}
	return m, nil
}

func handleMsg4StepInputBondName(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			var cmd tea.Cmd = nil
			if m.err != nil { // 只有当有错误的时候，按q才会退出程序
				cmd = tea.Quit
			}
			return m, cmd
		case "enter":
			return handleBondNameConfirm(m)
		}
	case tea.WindowSizeMsg:
		// do nothing
	}
	var cmd tea.Cmd = nil
	m.bondNameInput, cmd = m.bondNameInput.Update(msg)
	return m, cmd
}

func handleMsg4StepChooseNetInterfaces(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "up", "k", "shift+tab":
			m.prevIface()
		case "down", "j", "tab":
			m.nextIface()
		case " ": // 空格选中或去除选中状态
			m.selected[m.cursor] = !m.selected[m.cursor]
		case "enter":
			return handleChooseIfNameConfirm(m)
		}
	case tea.WindowSizeMsg:
		// do nothing
	}
	return m, nil
}

func handleChooseIfNameConfirm(m *Model) (tea.Model, tea.Cmd) {
	selectedCount := 0
	for _, v := range m.selected {
		if v {
			selectedCount++
		}
	}
	if selectedCount != 2 {
		m.err = errors.New("请选择两个物理网口")
		return m, nil
	}
	m.nextStep(StepChooseStaticIp)
	m.ifUsingStaticIpInput.Focus()
	return m, textinput.Blink
}

func handleBondNameConfirm(m *Model) (tea.Model, tea.Cmd) {
	if err := m.bondNameInput.Validate(m.bondNameInput.Value()); err != nil {
		m.err = err
		return m, nil
	}
	m.nextStep(StepChooseNetInterfaces)
	m.ifNames, m.err = GetPhysicalInterfaceNames()
	m.selected = make([]bool, len(m.ifNames))
	return m, nil
}

func handleMsg4StepInputStaticCfg(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	inputLen := len(m.staticIpCfgInputs)
	cmds := make([]tea.Cmd, inputLen)
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc": // 返回上一步
			m.nextStep(StepChooseStaticIp)
			return m, nil
		case "tab", "shift+tab", "up", "down":
			s := msg.String()
			if s == "tab" || s == "down" {
				m.nextStaticIpCfgInput()
			} else {
				m.prevStaticIpCfgInput()
			}
			for i := range m.staticIpCfgInputs {
				m.staticIpCfgInputs[i].input.Blur()
			}
			m.staticIpCfgInputs[m.staticIpCfgFormCursor].input.Focus()
		case "enter":
			for _, item := range m.staticIpCfgInputs {
				v := item.input.Value()
				if err := item.input.Validate(v); err != nil {
					m.err = err
					return m, nil
				}
			}
			m.nextStep(StepConfig)
			return applyBondConfig(true, m)
		}

	case tea.WindowSizeMsg:
		// do nothing
	}
	for i := range m.staticIpCfgInputs {
		m.staticIpCfgInputs[i].input, cmds[i] = m.staticIpCfgInputs[i].input.Update(msg)
	}
	return m, tea.Batch(cmds...)
}

func handleMsg4StepChooseStaticIp(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "enter":
			value := strings.TrimSpace(m.ifUsingStaticIpInput.Value())
			if value == "" {
				value = m.ifUsingStaticIpInput.Placeholder
			}
			if err := m.ifUsingStaticIpInput.Validate(value); err != nil {
				m.err = err
				return m, nil
			}

			ifUseStaticIp := value == "y" || value == "Y"
			if !ifUseStaticIp {
				m.nextStep(StepConfig)
				return applyBondConfig(false, m)
			}
			m.nextStep(StepInputStaticCfg)
			m.staticIpCfgInputs[0].input.Focus()
			return m, nil
		}
	case tea.WindowSizeMsg:
		// do nothing
	}
	var cmd tea.Cmd = nil
	m.ifUsingStaticIpInput, cmd = m.ifUsingStaticIpInput.Update(msg)
	return m, cmd
}

func renderStepConfig(m *Model) string {
	if m.err != nil {
		return colors.ErrorStyle.Render(m.err.Error())
	}
	s := colors.SuccessStyle.Render("配置成功，执行 systemctl restart network 后配置将生效") + "\n\n"
	s += colors.HelpStyle.Render("按任意键退出")
	return s
}

func renderStepInputBondName(m *Model) string {
	var s string
	s += colors.TitleStyle.Render("请输入 Bond 口名称") + "\n\n"
	s += m.bondNameInput.View() + "\n\n"

	if m.err != nil {
		s += colors.ErrorStyle.Render(m.err.Error()) + "\n\n"
	}
	s += colors.HelpStyle.Render("允许字符: 字母、数字、下划线(_)和连字符(-)") + "\n"
	s += colors.HelpStyle.Render("按回车继续，按 ctrl+c 退出")
	return s
}

func renderStepChooseNetInterfaces(m *Model) string {
	var s string
	s += colors.TitleStyle.Render("选择要绑定的两个物理网口") + "\n\n"
	// 显示网口列表
	for i, iface := range m.ifNames {
		// 确定当前行的样式
		var style lipgloss.Style
		if i == m.cursor {
			// 当前光标所在行
			style = colors.HighlightStyle
		} else if m.selected[i] {
			// 已选中的行
			style = colors.SelectedItemStyle
		} else {
			// 普通行
			style = colors.NormalItemStyle
		}
		// 添加选择标记
		marker := "[ ]"
		if m.selected[i] {
			marker = "[✓]"
		}
		s += style.Render(fmt.Sprintf("%s %s", marker, iface)) + "\n"
	}
	s += "\n"

	if m.err != nil {
		s += colors.ErrorStyle.Render(m.err.Error()) + "\n\n"
	}

	s += colors.HelpStyle.Render("使用 ↑/↓ 键移动，空格键选择/取消选择，回车确认配置")
	return s
}

func renderStepChooseStaticIp(m *Model) string {
	s := colors.TitleStyle.Render("是否使用静态IP？（y/N）") + "\n"
	s += m.ifUsingStaticIpInput.View() + "\n\n"
	if m.err != nil {
		s += colors.ErrorStyle.Render(m.err.Error()) + "\n\n"
	}
	s += colors.HelpStyle.Render("y 使用静态IP，N 使用DHCP，按回车确认，ctrl+c 退出")
	return s
}

func renderStepInputStaticCfg(m *Model) string {
	var b strings.Builder
	for i, item := range m.staticIpCfgInputs {
		b.WriteString(If(i == m.staticIpCfgFormCursor, colors.HighlightStyle, colors.TitleStyle).Render(item.label))
		b.WriteString(item.input.View())
		if i < len(m.staticIpCfgInputs)-1 {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n\n")
	if m.err != nil {
		b.WriteString(colors.ErrorStyle.Render(m.err.Error()))
		b.WriteString("\n\n")
	}
	b.WriteString(colors.HelpStyle.Render("使用 ↑/↓ 导航，回车确认配置"))
	return b.String()
}

func applyBondConfig(usingStaticIp bool, m *Model) (tea.Model, tea.Cmd) {
	bondName := strings.TrimSpace(m.bondNameInput.Value())
	if bondName == "" {
		bondName = m.bondNameInput.Placeholder
	}

	// 获取选中的网口
	var selectedInterfaces []string
	for i, selected := range m.selected {
		if selected {
			selectedInterfaces = append(selectedInterfaces, m.ifNames[i])
		}
	}

	var bondCfg bondIfCfg
	length, _ := strconv.Atoi(getInputValue(&m.staticIpCfgInputs[1].input))
	bondCfg = bondIfCfg{
		BondName:      bondName,
		UsingStaticIp: usingStaticIp,
		IP:            getInputValue(&m.staticIpCfgInputs[0].input),
		PrefixLength:  length,
		Gateway:       getInputValue(&m.staticIpCfgInputs[2].input),
		DNS:           getInputValue(&m.staticIpCfgInputs[3].input),
	}

	// 备份现有配置文件
	if err := backupExistingConfigs(bondName, selectedInterfaces); err != nil {
		m.err = fmt.Errorf("备份配置文件失败: %v", err)
		return m, nil
	}

	// 创建 Bond 配置文件
	if err := createBondConfig(&bondCfg); err != nil {
		m.err = fmt.Errorf("创建 Bond 配置文件失败: %v", err)
		return m, nil
	}

	// 创建 Slave 接口配置文件
	for _, iface := range selectedInterfaces {
		if err := createSlaveConfig(iface, bondName); err != nil {
			m.err = fmt.Errorf("创建 Slave 配置文件失败: %v", err)
			return m, nil
		}
	}

	return m, nil
}

func getInputValue(input *textinput.Model) string {
	value := input.Value()
	return If(value == "", input.Placeholder, value)
}

func createSlaveConfig(iface string, bondName string) error {
	configPath := fmt.Sprintf("/etc/sysconfig/network-scripts/ifcfg-%s", iface)

	config := `DEVICE=%s
TYPE=Ethernet
BOOTPROTO=none
ONBOOT=yes
MASTER=%s
SLAVE=yes
NM_CONTROLLED=no
`

	config = fmt.Sprintf(config, iface, bondName)

	// 写入配置文件
	file, err := os.Create(configPath)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = file.WriteString(config)
	return err
}

func createBondConfig(cfg *bondIfCfg) error {
	configPath := fmt.Sprintf("/etc/sysconfig/network-scripts/ifcfg-%s", cfg.BondName)

	config := `DEVICE={{ .BondName }}
TYPE=Bond
BONDING_MASTER=yes
ONBOOT=yes
BONDING_OPTS="mode=active-backup miimon=100"
NM_CONTROLLED=no
{{ if .UsingStaticIp }}
BOOTPROTO=static
IPADDR={{ .IP }}
PREFIX={{ .PrefixLength }}
DNS1={{ .DNS }}
{{ if ne .Gateway "" }}GATEWAY={{ .Gateway }} {{ end }}
{{ else }}
BOOTPROTO=dhcp
{{ end }}
`

	// 写入配置文件
	file, err := os.Create(configPath)
	if err != nil {
		return err
	}
	tpl, err := template.New("bondIf").Parse(config)
	if err != nil {
		return err
	}
	err = tpl.Execute(file, cfg)
	if err != nil {
		return err
	}
	defer file.Close()

	return nil
}

func backupExistingConfigs(bondName string, interfaces []string) error {
	configDir := "/etc/sysconfig/network-scripts/"
	backupDir := "/etc/sysconfig/network-scripts/backup/"

	// 创建备份目录
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return err
	}

	// 备份 Bond 配置文件
	bondConfig := fmt.Sprintf("ifcfg-%s", bondName)
	if _, err := os.Stat(configDir + bondConfig); err == nil {
		if err := exec.Command("cp", configDir+bondConfig, backupDir+bondConfig+".bak").Run(); err != nil {
			return err
		}
	}

	// 备份所有 Slave 接口配置文件
	for _, iface := range interfaces {
		slaveConfig := fmt.Sprintf("ifcfg-%s", iface)
		if _, err := os.Stat(configDir + slaveConfig); err == nil {
			if err := exec.Command("cp", configDir+slaveConfig, backupDir+slaveConfig+".bak").Run(); err != nil {
				return err
			}
		}
	}

	return nil
}
