package inspect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"bond-tool/internal/distro"
	"bond-tool/internal/runner"
)

// Status 是检查项结果等级。
type Status int

const (
	// StatusPass 表示检查通过。
	StatusPass Status = iota
	// StatusWarn 表示存在风险但可继续。
	StatusWarn
	// StatusFail 表示必须修复才能继续。
	StatusFail
	// StatusSkip 表示前置条件不满足，跳过检查。
	StatusSkip
)

// Marker 返回状态符号。
func (s Status) Marker() string {
	switch s {
	case StatusPass:
		return "[✓]"
	case StatusWarn:
		return "[!!]"
	case StatusFail:
		return "[×]"
	default:
		return "[-]"
	}
}

// Label 返回中文状态文本。
func (s Status) Label() string {
	switch s {
	case StatusPass:
		return "通过"
	case StatusWarn:
		return "警告"
	case StatusFail:
		return "失败"
	default:
		return "跳过"
	}
}

// Check 是一项诊断结果。
type Check struct {
	ID       string
	Title    string
	Status   Status
	Message  string
	Advice   string
	Duration time.Duration
}

// Doctor 执行一组系统检查。
type Doctor struct {
	Paths  distro.Paths
	Distro distro.Distro
	Runner runner.Runner
}

// Run 并发执行全部检查，单检查超时 5 秒。
func (d *Doctor) Run(ctx context.Context) []Check {
	checks := []struct {
		id    string
		title string
		fn    func(context.Context) Check
	}{
		{"distro", "操作系统支持", d.checkDistro},
		{"root", "运行权限", d.checkRoot},
		{"bonding", "内核 Bonding 支持", d.checkBonding},
		{"bonding-options", "bonding 模块参数", d.checkBondingOptions},
		{"services", "配置目录与命令", d.checkServices},
		{"netplan-files", "netplan 文件可解析性", d.checkNetplanFiles},
		{"cloud-init", "cloud-init 覆盖风险", d.checkCloudInit},
		{"interfaces", "物理网口", d.checkInterfaces},
		{"bonds", "现有 Bond 健康状态", d.checkBonds},
		{"syntax", "配置语法校验", d.checkSyntax},
	}

	results := make([]Check, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func(i int, id, title string, fn func(context.Context) Check) {
			defer wg.Done()
			start := time.Now()
			itemCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			res := fn(itemCtx)
			res.ID = id
			res.Title = title
			res.Duration = time.Since(start)
			results[i] = res
		}(i, c.id, c.title, c.fn)
	}
	wg.Wait()
	return results
}

// HasFailure 判断是否存在失败项。
func HasFailure(checks []Check) bool {
	for _, c := range checks {
		if c.Status == StatusFail {
			return true
		}
	}
	return false
}

func (d *Doctor) checkDistro(context.Context) Check {
	if !d.Distro.Supported() {
		return Check{
			Status:  StatusFail,
			Message: "当前系统不在支持范围内",
			Advice:  "仅支持 " + distro.SupportedSummary(),
		}
	}
	return Check{Status: StatusPass, Message: d.Distro.DisplayName()}
}

func (d *Doctor) checkRoot(context.Context) Check {
	if d.Paths.Root != "" {
		return Check{Status: StatusSkip, Message: "测试环境，跳过权限检查"}
	}
	if err := distro.CheckRoot(); err != nil {
		return Check{Status: StatusFail, Message: err.Error(), Advice: "使用 sudo 重新执行"}
	}
	return Check{Status: StatusPass, Message: "以 root 运行"}
}

func (d *Doctor) checkBonding(context.Context) Check {
	if BondingModuleLoaded(d.Paths) {
		masters := BondMasters(d.Paths)
		msg := "bonding 模块已加载"
		if len(masters) > 0 {
			msg += "，当前 Bond: " + strings.Join(masters, ", ")
		}
		return Check{Status: StatusPass, Message: msg}
	}
	if d.Distro.Backend == distro.BackendNetplan {
		return Check{
			Status:  StatusWarn,
			Message: "bonding 模块尚未加载",
			Advice:  "netplan 应用时会自动加载；如需手工加载可执行 modprobe bonding",
		}
	}
	return Check{
		Status:  StatusWarn,
		Message: "bonding 模块尚未加载",
		Advice:  "执行 modprobe bonding 后重试，或检查 /etc/modprobe.d 是否禁用了该模块",
	}
}

// checkBondingOptions 检查 modprobe 配置中的 max_bonds。
//
// max_bonds > 0 时，bonding 模块每次加载都会自动创建 bond0..N-1，
// 删除 ifcfg/netplan 配置也无法移除这些设备。
func (d *Doctor) checkBondingOptions(context.Context) Check {
	var offenders []string
	scanned := 0

	for _, dir := range []string{"/etc/modprobe.d", "/etc/modules-load.d"} {
		host := d.Paths.Host(dir)
		entries, err := os.ReadDir(host)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
				continue
			}
			scanned++
			data, err := os.ReadFile(filepath.Join(host, e.Name()))
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				if !strings.HasPrefix(line, "options") || !strings.Contains(line, "bonding") {
					continue
				}
				if n, ok := parseMaxBonds(line); ok && n > 0 {
					offenders = append(offenders, fmt.Sprintf("%s: %s", e.Name(), line))
				}
			}
		}
	}

	if len(offenders) > 0 {
		return Check{
			Status:  StatusWarn,
			Message: "bonding 模块会自动创建 Bond 设备：" + strings.Join(offenders, "；"),
			Advice: "max_bonds 大于 0 时每次加载模块都会创建 bond0..N-1，" +
				"删除配置也无法移除；建议注释掉该参数后执行 ip link del <名称>",
		}
	}
	if scanned == 0 {
		return Check{Status: StatusPass, Message: "未发现 modprobe 配置文件"}
	}
	return Check{Status: StatusPass, Message: "bonding 未配置 max_bonds"}
}

// parseMaxBonds 从 `options bonding max_bonds=1 miimon=100` 中提取 max_bonds。
func parseMaxBonds(line string) (int, bool) {
	for _, field := range strings.Fields(line) {
		value, ok := strings.CutPrefix(field, "max_bonds=")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.Trim(value, `"`))
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

func (d *Doctor) checkServices(context.Context) Check {
	switch d.Distro.Backend {
	case distro.BackendNetplan:
		if !dirExists(d.Paths.Host(d.Paths.NetplanDir())) {
			return Check{Status: StatusFail, Message: d.Paths.NetplanDir() + " 目录不存在", Advice: "确认系统使用 netplan 管理网络"}
		}
		if d.Paths.Root == "" && !distro.HasCommand("netplan") {
			return Check{Status: StatusFail, Message: "找不到 netplan 命令", Advice: "安装 netplan.io 后重试"}
		}
		return Check{Status: StatusPass, Message: "netplan 可用"}
	case distro.BackendIfcfg:
		if !dirExists(d.Paths.Host(d.Paths.IfcfgDir())) {
			return Check{Status: StatusFail, Message: d.Paths.IfcfgDir() + " 不存在", Advice: "确认系统使用 network-scripts 管理网络"}
		}
		if d.Paths.Root == "" && !distro.HasCommand("systemctl") {
			return Check{Status: StatusFail, Message: "找不到 systemctl 命令", Advice: "确认系统使用 systemd"}
		}
		return Check{Status: StatusPass, Message: "network-scripts 与 systemd 可用"}
	default:
		return Check{Status: StatusSkip, Message: "未识别的系统，已跳过"}
	}
}

// checkNetplanFiles 逐个校验 /etc/netplan 下的 YAML 是否可解析。
//
// netplan 1.x 起会跳过损坏的配置文件而继续生成其余配置，
// 这会让「整体失败」变成「部分网口静默丢失」，因此必须逐文件检查。
func (d *Doctor) checkNetplanFiles(context.Context) Check {
	if d.Distro.Backend != distro.BackendNetplan {
		return Check{Status: StatusSkip, Message: "仅 Ubuntu 需要检查"}
	}

	dir := d.Paths.Host(d.Paths.NetplanDir())
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Check{Status: StatusSkip, Message: "无法读取 " + d.Paths.NetplanDir()}
	}

	total := 0
	var broken []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		total++
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			broken = append(broken, e.Name()+"（无法读取）")
			continue
		}
		var probe map[string]any
		if err := yaml.Unmarshal(data, &probe); err != nil {
			broken = append(broken, fmt.Sprintf("%s（%s）", e.Name(), firstLine(err.Error())))
		}
	}

	if len(broken) > 0 {
		return Check{
			Status:  StatusFail,
			Message: "存在无法解析的 netplan 文件: " + strings.Join(broken, "；"),
			Advice: "netplan 1.x 会跳过损坏的配置文件，对应网口将不会被配置；" +
				"请修复或移走这些文件后重新执行",
		}
	}
	if total == 0 {
		return Check{
			Status:  StatusWarn,
			Message: "未发现 netplan 配置文件",
			Advice:  "确认网络由 netplan 管理；若使用 NetworkManager 或 ifupdown，本工具不适用",
		}
	}
	return Check{Status: StatusPass, Message: fmt.Sprintf("%d 个 netplan 文件均可解析", total)}
}

func (d *Doctor) checkCloudInit(context.Context) Check {
	if d.Distro.Backend != distro.BackendNetplan {
		return Check{Status: StatusSkip, Message: "仅 Ubuntu 需要检查"}
	}
	dir := d.Paths.Host(d.Paths.CloudCfgDir())
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Check{Status: StatusPass, Message: "未检测到 cloud-init 网络配置"}
	}
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		if strings.Contains(name, "network") || strings.Contains(name, "netcfg") {
			return Check{
				Status:  StatusWarn,
				Message: "cloud-init 可能覆盖网络配置: " + e.Name(),
				Advice: fmt.Sprintf("在 %s/99-disable-network-config.cfg 中写入 network: {config: disabled}",
					d.Paths.CloudCfgDir()),
			}
		}
	}
	if _, err := os.Stat(filepath.Join(d.Paths.Host(d.Paths.NetplanDir()), "50-cloud-init.yaml")); err == nil {
		return Check{
			Status:  StatusWarn,
			Message: "存在 50-cloud-init.yaml",
			Advice:  "60-bond-*.yaml 优先级更高，但仍建议关闭 cloud-init 网络配置以免重启后被改写",
		}
	}
	return Check{Status: StatusPass, Message: "未发现 cloud-init 网络覆盖风险"}
}

func (d *Doctor) checkInterfaces(context.Context) Check {
	candidates, err := PhysicalCandidates(d.Paths)
	if err != nil {
		return Check{Status: StatusFail, Message: err.Error()}
	}
	if len(candidates) < 2 {
		return Check{
			Status:  StatusFail,
			Message: fmt.Sprintf("可用物理网口不足（%d 个）", len(candidates)),
			Advice:  "确认网卡驱动已加载；已被占用的网口需要先从原 Bond/网桥中移除",
		}
	}
	var down []string
	for _, c := range candidates {
		if !c.Up() {
			down = append(down, c.Name)
		}
	}
	if len(down) > 0 {
		return Check{
			Status:  StatusWarn,
			Message: fmt.Sprintf("可用网口 %d 个，其中未连接: %s", len(candidates), strings.Join(down, ", ")),
			Advice:  "未连接的网口加入 Bond 会导致链路降级，请确认网线已插好",
		}
	}
	return Check{Status: StatusPass, Message: fmt.Sprintf("可用物理网口 %d 个: %s", len(candidates), joinNames(candidates))}
}

func (d *Doctor) checkBonds(context.Context) Check {
	bonds, err := ListBonds(d.Paths)
	if err != nil {
		return Check{Status: StatusFail, Message: err.Error()}
	}
	if len(bonds) == 0 {
		return Check{Status: StatusPass, Message: "当前没有 Bond 接口"}
	}
	var problems []string
	for _, b := range bonds {
		if !b.Up() {
			problems = append(problems, fmt.Sprintf("%s 整体链路 down", b.Name))
		}
		for _, s := range b.Slaves {
			if !s.Up() {
				problems = append(problems, fmt.Sprintf("%s 的成员口 %s down", b.Name, s.Interface))
			}
		}
	}
	if len(problems) > 0 {
		return Check{
			Status:  StatusWarn,
			Message: strings.Join(problems, "；"),
			Advice:  "检查网线与交换机端口状态，确认对端是否已配置聚合",
		}
	}
	return Check{Status: StatusPass, Message: fmt.Sprintf("%d 个 Bond 链路均正常", len(bonds))}
}

func (d *Doctor) checkSyntax(ctx context.Context) Check {
	if d.Runner == nil {
		return Check{Status: StatusSkip, Message: "缺少命令执行器"}
	}
	var cmd []string
	switch d.Distro.Backend {
	case distro.BackendNetplan:
		cmd = []string{"netplan", "generate"}
	case distro.BackendIfcfg:
		return Check{Status: StatusPass, Message: "ifcfg 为纯文本格式，无需额外语法校验"}
	default:
		return Check{Status: StatusSkip, Message: "未识别的系统"}
	}

	res, err := d.Runner.Run(ctx, 5*time.Second, cmd[0], cmd[1:]...)
	if err != nil {
		return Check{
			Status:  StatusFail,
			Message: "netplan 语法校验失败",
			Advice:  fmt.Sprintf("检查 %s 下的 YAML 缩进与键名；输出: %s", d.Paths.NetplanDir(), truncate(res.Combined(), 300)),
		}
	}
	return Check{Status: StatusPass, Message: "netplan generate 通过"}
}

// IPConflictCheck 使用 arping 探测目标地址是否已被占用。
// 未安装 arping 时返回跳过。
func IPConflictCheck(ctx context.Context, r runner.Runner, iface, ip string) Check {
	title := "地址冲突检测 " + ip
	if r == nil || !distro.HasCommand("arping") {
		return Check{
			ID:      "ip-conflict",
			Title:   title,
			Status:  StatusSkip,
			Message: "未安装 arping，无法检测地址冲突",
			Advice:  "安装 iputils-arping 后可自动检测",
		}
	}
	res, err := r.Run(ctx, 5*time.Second, "arping", "-D", "-c", "2", "-w", "3", "-I", iface, ip)
	if err != nil {
		return Check{
			ID:      "ip-conflict",
			Title:   title,
			Status:  StatusWarn,
			Message: "检测到疑似地址冲突",
			Advice:  "更换 IP 或确认该地址未被其它设备占用；输出: " + truncate(res.Combined(), 200),
		}
	}
	return Check{ID: "ip-conflict", Title: title, Status: StatusPass, Message: "未检测到冲突"}
}

func joinNames(list []Interface) string {
	names := make([]string, 0, len(list))
	for _, i := range list {
		names = append(names, i.Name)
	}
	return strings.Join(names, ", ")
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// firstLine 取首行并限制长度，YAML 解析错误往往带多行上下文。
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return truncate(s, 100)
}
