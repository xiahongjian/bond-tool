package render

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"sort"

	"gopkg.in/yaml.v3"

	"bond-tool/internal/distro"
	"bond-tool/internal/model"
)

// netplanMode 是 netplan 配置文件的权限，必须是 0600，否则 netplan 会告警。
const netplanMode os.FileMode = 0o600

// netplanHeader 是固定注释头，不含时间戳以保证 golden 测试稳定。
const netplanHeader = "# 由 bond-tool 生成，请勿手工编辑。\n"

// ubuntuRenderer 生成 /etc/netplan/60-bond-<name>.yaml。
type ubuntuRenderer struct {
	paths distro.Paths
}

func (r *ubuntuRenderer) Backend() distro.BondBackend { return distro.BackendNetplan }

func (r *ubuntuRenderer) BondConfigPath(bondName string) string {
	return path.Join(r.paths.NetplanDir(), "60-bond-"+bondName+".yaml")
}

func (r *ubuntuRenderer) Render(cfg model.BondConfig) ([]FileArtifact, error) {
	slaves := append([]string(nil), cfg.Slaves...)
	sort.Strings(slaves)

	ethernets := make(map[string]netplanEthernet, len(slaves))
	for _, s := range slaves {
		ethernets[s] = netplanEthernet{}
	}

	bond := netplanBond{
		Interfaces: slaves,
		Parameters: netplanParameters{Mode: cfg.Mode.String()},
	}
	if cfg.MIIMonitor > 0 {
		v := cfg.MIIMonitor
		bond.Parameters.MIIMonitorInterval = &v
	}
	if cfg.Mode.SupportsLACP() && cfg.LACPRate != "" {
		bond.Parameters.LACPRate = cfg.LACPRate
	}
	if cfg.Mode.SupportsHashPolicy() && cfg.HashPolicy != "" {
		bond.Parameters.TransmitHashPolicy = cfg.HashPolicy
	}
	if cfg.Mode.SupportsPrimary() && cfg.Primary != "" {
		bond.Parameters.Primary = cfg.Primary
	}
	if cfg.UpDelay > 0 {
		v := cfg.UpDelay
		bond.Parameters.UpDelay = &v
	}
	if cfg.DownDelay > 0 {
		v := cfg.DownDelay
		bond.Parameters.DownDelay = &v
	}

	if cfg.DHCP {
		bond.DHCP4 = true
	} else {
		bond.Addresses = []string{cfg.CIDR()}
		if cfg.Gateway != "" {
			// 使用 0.0.0.0/0 而非 to: default，兼容 Ubuntu 20.04 自带的 netplan 0.99。
			bond.Routes = []netplanRoute{{To: "0.0.0.0/0", Via: cfg.Gateway}}
		}
		if len(cfg.DNSServers) > 0 {
			bond.Nameservers = &netplanNameservers{Addresses: append([]string(nil), cfg.DNSServers...)}
		}
	}

	doc := netplanDoc{
		Network: netplanNetwork{
			Version:   2,
			Renderer:  "networkd",
			Ethernets: ethernets,
			Bonds:     map[string]netplanBond{cfg.Name: bond},
		},
	}

	content, err := marshalNetplan(doc)
	if err != nil {
		return nil, err
	}

	return []FileArtifact{{
		Path:        r.BondConfigPath(cfg.Name),
		Content:     content,
		Mode:        netplanMode,
		Description: "netplan Bond 配置",
	}}, nil
}

func (r *ubuntuRenderer) RenderDelete(cfg model.BondConfig, _ map[string][]byte) ([]FileArtifact, error) {
	// 成员口配置与 Bond 在同一个 netplan 文件中，删除该文件即可；
	// 更早的 netplan 文件（如 cloud-init 生成的）会重新接管这些网口。
	return []FileArtifact{{
		Path:        r.BondConfigPath(cfg.Name),
		Mode:        netplanMode,
		Delete:      true,
		Description: "删除 netplan Bond 配置",
	}}, nil
}

func (r *ubuntuRenderer) BackupPaths(cfg model.BondConfig) []string {
	return []string{r.BondConfigPath(cfg.Name)}
}

func (r *ubuntuRenderer) PrecheckCmds() [][]string {
	return [][]string{{"netplan", "generate"}}
}

func (r *ubuntuRenderer) ApplyCmds() [][]string {
	return [][]string{{"netplan", "apply"}}
}

// RemoveDeviceCmds 返回 nil：netplan apply 会根据配置差异删除 netdev，
// 不需要额外清理内核设备。
func (r *ubuntuRenderer) RemoveDeviceCmds(string) [][]string {
	return nil
}

func marshalNetplan(doc netplanDoc) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(netplanHeader)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("生成 netplan 配置失败: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("生成 netplan 配置失败: %w", err)
	}
	return buf.Bytes(), nil
}

// netplan 文档结构。字段顺序即输出顺序。
type netplanDoc struct {
	Network netplanNetwork `yaml:"network"`
}

type netplanNetwork struct {
	Version   int                        `yaml:"version"`
	Renderer  string                     `yaml:"renderer,omitempty"`
	Ethernets map[string]netplanEthernet `yaml:"ethernets,omitempty"`
	Bonds     map[string]netplanBond     `yaml:"bonds,omitempty"`
}

// netplanEthernet 为空结构，输出为 `enp1s0: {}`。
type netplanEthernet struct{}

type netplanBond struct {
	Interfaces  []string            `yaml:"interfaces"`
	Parameters  netplanParameters   `yaml:"parameters"`
	DHCP4       bool                `yaml:"dhcp4,omitempty"`
	Addresses   []string            `yaml:"addresses,omitempty"`
	Routes      []netplanRoute      `yaml:"routes,omitempty"`
	Nameservers *netplanNameservers `yaml:"nameservers,omitempty"`
}

type netplanParameters struct {
	Mode               string `yaml:"mode"`
	MIIMonitorInterval *int   `yaml:"mii-monitor-interval,omitempty"`
	LACPRate           string `yaml:"lacp-rate,omitempty"`
	TransmitHashPolicy string `yaml:"transmit-hash-policy,omitempty"`
	Primary            string `yaml:"primary,omitempty"`
	UpDelay            *int   `yaml:"up-delay,omitempty"`
	DownDelay          *int   `yaml:"down-delay,omitempty"`
}

type netplanRoute struct {
	To  string `yaml:"to"`
	Via string `yaml:"via"`
}

type netplanNameservers struct {
	Addresses []string `yaml:"addresses"`
}
