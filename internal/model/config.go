// Package model 定义与发行版无关的 Bond 配置数据模型。
package model

import (
	"fmt"
	"strconv"
	"strings"
)

// BondMode 是 Bond 工作模式的语义化表示。
// UI 与 CLI 只使用这里定义的语义值，由各发行版渲染器负责序列化，
// 避免出现"netplan 需要字符串、ifcfg 需要数字"的耦合。
type BondMode string

const (
	ModeBalanceRR     BondMode = "balance-rr"    // 0
	ModeActiveBackup  BondMode = "active-backup" // 1
	ModeBalanceXOR    BondMode = "balance-xor"   // 2
	ModeBroadcast     BondMode = "broadcast"     // 3
	Mode8023AD        BondMode = "802.3ad"       // 4
	ModeBalanceTLB    BondMode = "balance-tlb"   // 5
	ModeBalanceALB    BondMode = "balance-alb"   // 6
)

// LACP 速率取值。
const (
	LACPSlow = "slow"
	LACPFast = "fast"
)

// HashPolicies 是 xmit_hash_policy 允许的取值。
var HashPolicies = []string{"layer2", "layer2+3", "layer3+4", "encap2+3", "encap3+4"}

// ModeInfo 描述一种 Bond 模式的展示信息。
type ModeInfo struct {
	Mode    BondMode
	Number  int
	Summary string
	UseCase string
}

// Modes 按 mode 编号顺序排列，供 UI 列表直接使用。
var Modes = []ModeInfo{
	{ModeBalanceRR, 0, "轮询，吞吐优先", "无需交换机配置可做静态聚合，适合大流量且交换机支持 port-channel 的场景"},
	{ModeActiveBackup, 1, "主备，故障自动切换", "交换机无需任何配置，最通用的高可用方案"},
	{ModeBalanceXOR, 2, "按哈希分流", "需交换机配置静态聚合，适合多会话并发"},
	{ModeBroadcast, 3, "所有成员口广播", "特殊容错场景，带宽浪费严重"},
	{Mode8023AD, 4, "动态聚合（LACP）", "需交换机配置 LACP 端口组，链路状态可协商，推荐用于服务器互联"},
	{ModeBalanceTLB, 5, "自适应发送负载均衡", "无需交换机配置，仅下行流量由单口承载"},
	{ModeBalanceALB, 6, "自适应收发负载均衡", "无需交换机配置，依赖 ARP 协商，部分交换机不兼容"},
}

var modeNumbers = map[BondMode]int{
	ModeBalanceRR:    0,
	ModeActiveBackup: 1,
	ModeBalanceXOR:   2,
	ModeBroadcast:    3,
	Mode8023AD:       4,
	ModeBalanceTLB:   5,
	ModeBalanceALB:   6,
}

// Number 返回模式编号，非法模式返回 -1。
func (m BondMode) Number() int {
	if n, ok := modeNumbers[m]; ok {
		return n
	}
	return -1
}

// Valid 判断是否为受支持的模式。
func (m BondMode) Valid() bool {
	_, ok := modeNumbers[m]
	return ok
}

func (m BondMode) String() string { return string(m) }

// Display 返回 "4 802.3ad" 形式的展示文本。
func (m BondMode) Display() string {
	if !m.Valid() {
		return string(m)
	}
	return fmt.Sprintf("%d %s", m.Number(), m)
}

// SupportsLACP 表示该模式是否使用 LACP 协商参数。
func (m BondMode) SupportsLACP() bool { return m == Mode8023AD }

// SupportsHashPolicy 表示该模式是否支持 xmit_hash_policy。
func (m BondMode) SupportsHashPolicy() bool {
	return m == Mode8023AD || m == ModeBalanceXOR
}

// SupportsPrimary 表示该模式是否支持 primary 指定主网口。
func (m BondMode) SupportsPrimary() bool { return m == ModeActiveBackup }

// ModeFromNumber 按编号查找模式。
func ModeFromNumber(n int) (BondMode, error) {
	for mode, num := range modeNumbers {
		if num == n {
			return mode, nil
		}
	}
	return "", fmt.Errorf("不支持的 Bond 模式编号: %d", n)
}

// ParseMode 接受 "4"、"802.3ad"、"active-backup" 等写法。
func ParseMode(s string) (BondMode, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("Bond 模式不能为空")
	}
	if n, err := strconv.Atoi(s); err == nil {
		return ModeFromNumber(n)
	}
	mode := BondMode(strings.ToLower(s))
	if !mode.Valid() {
		return "", fmt.Errorf("不支持的 Bond 模式: %s", s)
	}
	return mode, nil
}

// BondConfig 是一次 Bond 配置的完整描述，与发行版无关。
type BondConfig struct {
	Name string
	// Slaves 是成员物理网口名称，至少两个。
	Slaves []string
	Mode   BondMode
	// MIIMonitor 是链路检测间隔，单位毫秒，0 表示关闭。
	MIIMonitor int
	// LACPRate 仅 802.3ad 使用，取值 slow/fast。
	LACPRate string
	// HashPolicy 仅 802.3ad / balance-xor 使用。
	HashPolicy string
	// Primary 仅 active-backup 使用。
	Primary   string
	UpDelay   int
	DownDelay int

	DHCP         bool
	Address      string
	PrefixLength int
	Gateway      string
	DNSServers   []string
}

// DefaultConfig 返回与旧版本行为一致的默认配置：
// active-backup + miimon=100 + DHCP。
// 与模式相关的参数保持为空，由 WithModeDefaults 在选定模式后补齐，
// 避免产生「active-backup 却带 lacp_rate」这类非法组合。
func DefaultConfig() BondConfig {
	return BondConfig{
		Name:       "bond0",
		Mode:       ModeActiveBackup,
		MIIMonitor: 100,
		DHCP:       true,
	}
}

// WithModeDefaults 在参数为空时按模式补齐默认值；不会清除已有值，
// 非法的显式组合仍由 validate 报错。
func (c BondConfig) WithModeDefaults() BondConfig {
	if c.Mode.SupportsLACP() {
		if c.LACPRate == "" {
			c.LACPRate = LACPSlow
		}
		if c.HashPolicy == "" {
			c.HashPolicy = "layer3+4"
		}
		return c
	}
	if c.Mode.SupportsHashPolicy() && c.HashPolicy == "" {
		c.HashPolicy = "layer2+3"
	}
	return c
}

// CIDR 返回静态地址的 CIDR 表示，如 192.168.1.10/24。
func (c BondConfig) CIDR() string {
	if c.Address == "" {
		return ""
	}
	return fmt.Sprintf("%s/%d", c.Address, c.PrefixLength)
}

// Clone 返回深拷贝，避免 UI 模型之间共享切片。
func (c BondConfig) Clone() BondConfig {
	out := c
	out.Slaves = append([]string(nil), c.Slaves...)
	out.DNSServers = append([]string(nil), c.DNSServers...)
	return out
}
