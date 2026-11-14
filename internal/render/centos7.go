package render

import (
	"fmt"
	"os"
	"path"
	"strings"

	"bond-tool/internal/distro"
	"bond-tool/internal/model"
)

const ifcfgMode os.FileMode = 0o644

// centos7Renderer 生成 /etc/sysconfig/network-scripts/ifcfg-* 文件。
type centos7Renderer struct {
	paths distro.Paths
}

func (r *centos7Renderer) Backend() distro.BondBackend { return distro.BackendIfcfg }

func (r *centos7Renderer) BondConfigPath(bondName string) string {
	return path.Join(r.paths.IfcfgDir(), "ifcfg-"+bondName)
}

func (r *centos7Renderer) slaveConfigPath(iface string) string {
	return path.Join(r.paths.IfcfgDir(), "ifcfg-"+iface)
}

func (r *centos7Renderer) Render(cfg model.BondConfig) ([]FileArtifact, error) {
	bond, err := r.renderBond(cfg)
	if err != nil {
		return nil, err
	}
	artifacts := []FileArtifact{bond}
	for _, iface := range cfg.Slaves {
		artifacts = append(artifacts, FileArtifact{
			Path:        r.slaveConfigPath(iface),
			Content:     []byte(renderSlaveIfcfg(iface, cfg.Name)),
			Mode:        ifcfgMode,
			Description: fmt.Sprintf("成员口 %s 配置", iface),
		})
	}
	return artifacts, nil
}

func (r *centos7Renderer) renderBond(cfg model.BondConfig) (FileArtifact, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "DEVICE=%s\n", cfg.Name)
	b.WriteString("TYPE=Bond\n")
	b.WriteString("BONDING_MASTER=yes\n")
	b.WriteString("ONBOOT=yes\n")
	fmt.Fprintf(&b, "BONDING_OPTS=\"%s\"\n", bondOptions(cfg))
	b.WriteString("NM_CONTROLLED=no\n")

	if cfg.DHCP {
		b.WriteString("BOOTPROTO=dhcp\n")
	} else {
		b.WriteString("BOOTPROTO=static\n")
		fmt.Fprintf(&b, "IPADDR=%s\n", cfg.Address)
		fmt.Fprintf(&b, "PREFIX=%d\n", cfg.PrefixLength)
		if cfg.Gateway != "" {
			fmt.Fprintf(&b, "GATEWAY=%s\n", cfg.Gateway)
		}
		for i, dns := range cfg.DNSServers {
			fmt.Fprintf(&b, "DNS%d=%s\n", i+1, dns)
		}
	}

	return FileArtifact{
		Path:        r.BondConfigPath(cfg.Name),
		Content:     []byte(b.String()),
		Mode:        ifcfgMode,
		Description: "Bond 主配置",
	}, nil
}

// RenderDelete 删除 Bond 主配置；成员口优先还原备份内容，
// 没有备份时写入不含 MASTER/SLAVE 的中性配置，避免留下指向不存在 Bond 的从口。
func (r *centos7Renderer) RenderDelete(cfg model.BondConfig, originals map[string][]byte) ([]FileArtifact, error) {
	artifacts := []FileArtifact{{
		Path:        r.BondConfigPath(cfg.Name),
		Mode:        ifcfgMode,
		Delete:      true,
		Description: "删除 Bond 主配置",
	}}

	for _, iface := range cfg.Slaves {
		p := r.slaveConfigPath(iface)
		if original, ok := originals[p]; ok && len(original) > 0 {
			artifacts = append(artifacts, FileArtifact{
				Path:        p,
				Content:     original,
				Mode:        ifcfgMode,
				Description: fmt.Sprintf("还原成员口 %s 配置", iface),
			})
			continue
		}
		artifacts = append(artifacts, FileArtifact{
			Path:        p,
			Content:     []byte(neutralSlaveIfcfg(iface)),
			Mode:        ifcfgMode,
			Description: fmt.Sprintf("重置成员口 %s 配置", iface),
		})
	}
	return artifacts, nil
}

func (r *centos7Renderer) BackupPaths(cfg model.BondConfig) []string {
	paths := []string{r.BondConfigPath(cfg.Name)}
	for _, iface := range cfg.Slaves {
		paths = append(paths, r.slaveConfigPath(iface))
	}
	return paths
}

func (r *centos7Renderer) PrecheckCmds() [][]string { return nil }

func (r *centos7Renderer) ApplyCmds() [][]string {
	return [][]string{{"systemctl", "restart", "network"}}
}

// RemoveDeviceCmds 先关闭再删除内核 bond 设备。
//
// CentOS 7 的 network 服务只根据 ifcfg 处理接口，删掉 ifcfg-bond0 后
// 设备仍留在内核里，/proc/net/bonding/bond0 也不会消失，必须显式删除。
func (r *centos7Renderer) RemoveDeviceCmds(bondName string) [][]string {
	return [][]string{
		{"ip", "link", "set", bondName, "down"},
		{"ip", "link", "del", bondName},
	}
}

func renderSlaveIfcfg(iface, bondName string) string {
	return fmt.Sprintf(`DEVICE=%s
TYPE=Ethernet
BOOTPROTO=none
ONBOOT=yes
MASTER=%s
SLAVE=yes
NM_CONTROLLED=no
`, iface, bondName)
}

func neutralSlaveIfcfg(iface string) string {
	return fmt.Sprintf(`DEVICE=%s
TYPE=Ethernet
BOOTPROTO=none
ONBOOT=yes
NM_CONTROLLED=no
`, iface)
}

// bondOptions 组装 BONDING_OPTS，仅在该模式支持时输出对应参数。
func bondOptions(cfg model.BondConfig) string {
	parts := []string{
		"mode=" + cfg.Mode.String(),
		fmt.Sprintf("miimon=%d", cfg.MIIMonitor),
	}
	if cfg.Mode.SupportsLACP() && cfg.LACPRate != "" {
		parts = append(parts, "lacp_rate="+cfg.LACPRate)
	}
	if cfg.Mode.SupportsHashPolicy() && cfg.HashPolicy != "" {
		parts = append(parts, "xmit_hash_policy="+cfg.HashPolicy)
	}
	if cfg.Mode.SupportsPrimary() && cfg.Primary != "" {
		parts = append(parts, "primary="+cfg.Primary)
	}
	if cfg.UpDelay > 0 {
		parts = append(parts, fmt.Sprintf("updelay=%d", cfg.UpDelay))
	}
	if cfg.DownDelay > 0 {
		parts = append(parts, fmt.Sprintf("downdelay=%d", cfg.DownDelay))
	}
	return strings.Join(parts, " ")
}
