package internal

import (
	"bond-tool/colors"
	"errors"
	"fmt"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

type Step int

const (
	StepInputBondName Step = iota
	StepChooseNetInterfaces
	StepConfig
)

type Model struct {
	err           error           // 错误
	step          Step            // 命令阶段
	bondNameInput textinput.Model // bond网口名称input
	ifNames       []string        // 所有物理网口名称
	cursor        int             // 现着物理网口时游标索引
	selected      []bool          // 记录着所有物理网口的选中状态
}

func InitialModel() Model {
	return Model{
		step:          StepInputBondName,
		bondNameInput: newBondNameInput(),
		cursor:        0,
	}
}

func (m Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m.step {
	case StepInputBondName:
		return handleMsg4StepInputBondName(m, msg)
	case StepChooseNetInterfaces:
		return handleMsg4StepChooseNetInterfaces(m, msg)
	case StepConfig:
		return handleMsg4StepConfig(m, msg)
	}
	return m, nil
}

func handleMsg4StepConfig(m Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.KeyMsg:
		return m, tea.Quit
	case tea.WindowSizeMsg:
		// do nothing
	}
	return m, nil
}

func handleMsg4StepInputBondName(m Model, msg tea.Msg) (tea.Model, tea.Cmd) {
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
			//m.step = StepChooseNetInterfaces
			//return m, nil
			return handleBondNameConfirm(m)
		}
	case tea.WindowSizeMsg:
		// do nothing
	}
	var cmd tea.Cmd = nil
	m.bondNameInput, cmd = m.bondNameInput.Update(msg)
	return m, cmd
}

func handleMsg4StepChooseNetInterfaces(m Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.ifNames)-1 {
				m.cursor++
			}
		// 空格选中或去除选中状态
		case " ":
			m.selected[m.cursor] = !m.selected[m.cursor]
		case "enter":
			return handleChooseIfNameConfirm(m)
		}
	case tea.WindowSizeMsg:
		// do nothing
	}
	return m, nil
}

func handleChooseIfNameConfirm(m Model) (tea.Model, tea.Cmd) {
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
	m.err = nil
	m.step = StepConfig
	return applyBondConfig(m)
}

func handleBondNameConfirm(m Model) (tea.Model, tea.Cmd) {
	if err := m.bondNameInput.Validate(m.bondNameInput.Value()); err != nil {
		m.err = err
		return m, nil
	}
	m.step = StepChooseNetInterfaces
	m.ifNames, m.err = GetPhysicalInterfaceNames()
	m.selected = make([]bool, len(m.ifNames))
	return m, nil
}

func applyBondConfig(m Model) (tea.Model, tea.Cmd) {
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

	// 备份现有配置文件
	if err := backupExistingConfigs(bondName, selectedInterfaces); err != nil {
		m.err = fmt.Errorf("备份配置文件失败: %v", err)
		return m, nil
	}

	// 创建 Bond 配置文件
	if err := createBondConfig(bondName, selectedInterfaces); err != nil {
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

func createBondConfig(bondName string, interfaces []string) error {
	configPath := fmt.Sprintf("/etc/sysconfig/network-scripts/ifcfg-%s", bondName)

	config := `DEVICE=%s
TYPE=Bond
BONDING_MASTER=yes
ONBOOT=yes
BOOTPROTO=dhcp
BONDING_OPTS="mode=active-backup miimon=100"
NM_CONTROLLED=no
`

	config = fmt.Sprintf(config, bondName)

	// 写入配置文件
	file, err := os.Create(configPath)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = file.WriteString(config)
	return err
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

// 验证 Bond 名称是否合法
func isValidBondName(name string) bool {
	// 允许字母、数字、下划线和连字符
	match, _ := regexp.MatchString("^[a-zA-Z0-9_-]+$", name)
	return match && len(name) > 0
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
		if !isValidBondName(s) {
			return errors.New("bond口名称只允许包含字母、数字、下划线和连字符")
		}
		return nil
	}
	return ti
}

func (m Model) View() string {
	switch m.step {
	case StepInputBondName:
		return renderStepInputBondName(m)
	case StepChooseNetInterfaces:
		return renderStepChooseNetInterfaces(m)
	case StepConfig:
		return renderStepConfig(m)
	}
	return colors.ErrorStyle.Render("unknown step")
}

func renderStepConfig(m Model) string {
	if m.err != nil {
		return colors.ErrorStyle.Render(m.err.Error())
	}
	s := colors.SuccessStyle.Render("配置成功，执行 systemctl restart network 后配置将生效") + "\n\n"
	s += colors.HelpStyle.Render("按任意键退出")
	return s
}

func renderStepInputBondName(m Model) string {
	var s string
	s += colors.TitleStyle.Render("请输入 Bond 口名称") + "\n\n"
	s += m.bondNameInput.View() + "\n\n"

	if m.err != nil {
		s += colors.ErrorStyle.Render(m.err.Error()) + "\n\n"
	}
	s += colors.HelpStyle.Render("允许字符: 字母、数字、下划线(_)和连字符(-)\n按回车继续，按 Ctrl+c 退出")
	return s
}

func renderStepChooseNetInterfaces(m Model) string {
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

	// 显示已选择的网口
	var selected []string
	for i, sel := range m.selected {
		if sel {
			selected = append(selected, m.ifNames[i])
		}
	}

	if m.err != nil {
		s += colors.ErrorStyle.Render(m.err.Error()) + "\n"
	}

	s += "\n" + colors.HelpStyle.Render("使用 ↑/↓ 键移动，空格键选择/取消选择，回车确认配置")
	return s
}
