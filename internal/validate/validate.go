// Package validate 提供与发行版无关的配置校验。
package validate

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"

	"bond-tool/internal/model"
)

// ifNameRe 限制网口名只允许安全字符，避免路径与命令注入。
var ifNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

// 网口名长度上限：内核 IFNAMSIZ 为 16，包含结尾的 NUL。
const maxIfNameLen = 15

// Name 校验 Bond 名称。
func Name(name string) error {
	if name == "" {
		return errors.New("Bond 名称不能为空")
	}
	if len(name) > maxIfNameLen {
		return fmt.Errorf("Bond 名称不能超过 %d 个字符", maxIfNameLen)
	}
	if !ifNameRe.MatchString(name) {
		return errors.New("Bond 名称只允许字母、数字、下划线(_)、点(.)和连字符(-)")
	}
	if name == "." || name == ".." {
		return errors.New("Bond 名称不合法")
	}
	return nil
}

// InterfaceName 校验网口名是否安全。
func InterfaceName(name string) error {
	if name == "" {
		return errors.New("网口名称不能为空")
	}
	if len(name) > maxIfNameLen {
		return fmt.Errorf("网口名称不能超过 %d 个字符: %s", maxIfNameLen, name)
	}
	if !ifNameRe.MatchString(name) {
		return fmt.Errorf("网口名称包含非法字符: %s", name)
	}
	return nil
}

// Slaves 校验成员网口列表。
func Slaves(slaves []string) error {
	if len(slaves) < 2 {
		return errors.New("至少需要选择两个物理网口")
	}
	seen := make(map[string]struct{}, len(slaves))
	for _, s := range slaves {
		if err := InterfaceName(s); err != nil {
			return err
		}
		if _, ok := seen[s]; ok {
			return fmt.Errorf("网口重复: %s", s)
		}
		seen[s] = struct{}{}
	}
	return nil
}

// IPv4 校验点分十进制 IPv4 地址。
func IPv4(s string) error {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return fmt.Errorf("不是合法的 IP 地址: %s", s)
	}
	if ip.To4() == nil {
		return fmt.Errorf("目前只支持 IPv4 地址: %s", s)
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("不能使用该特殊地址: %s", s)
	}
	return nil
}

// PrefixLen 校验掩码长度。
func PrefixLen(n int) error {
	if n < 1 || n > 32 {
		return fmt.Errorf("掩码长度必须在 1-32 之间，当前为 %d", n)
	}
	return nil
}

// Gateway 校验网关地址，并检查其是否与主机地址同网段。
func Gateway(ip, gateway string, prefix int) error {
	if gateway == "" {
		return nil
	}
	if err := IPv4(gateway); err != nil {
		return fmt.Errorf("网关地址不合法: %v", err)
	}
	if same, err := SameSubnet(ip, gateway, prefix); err != nil {
		return err
	} else if !same {
		return fmt.Errorf("网关 %s 与地址 %s/%d 不在同一网段", gateway, ip, prefix)
	}
	return nil
}

// SameSubnet 判断两个地址在给定前缀下是否同网段。
func SameSubnet(ip, other string, prefix int) (bool, error) {
	if err := IPv4(ip); err != nil {
		return false, err
	}
	if err := IPv4(other); err != nil {
		return false, err
	}
	if err := PrefixLen(prefix); err != nil {
		return false, err
	}
	_, network, err := net.ParseCIDR(fmt.Sprintf("%s/%d", ip, prefix))
	if err != nil {
		return false, err
	}
	return network.Contains(net.ParseIP(other)), nil
}

// DNS 校验 DNS 列表。
func DNS(servers []string) error {
	if len(servers) > 3 {
		return errors.New("DNS 最多填写三个")
	}
	for _, s := range servers {
		if err := IPv4(s); err != nil {
			return fmt.Errorf("DNS 地址不合法: %v", err)
		}
	}
	return nil
}

// ModeParams 校验模式与高级参数的联动关系。
func ModeParams(cfg model.BondConfig) error {
	if !cfg.Mode.Valid() {
		return fmt.Errorf("不支持的 Bond 模式: %s", cfg.Mode)
	}
	if cfg.MIIMonitor < 0 || cfg.MIIMonitor > 60000 {
		return fmt.Errorf("链路检测间隔必须在 0-60000 毫秒之间，当前为 %d", cfg.MIIMonitor)
	}
	if cfg.MIIMonitor > 0 && cfg.MIIMonitor < 10 {
		return errors.New("链路检测间隔不能小于 10 毫秒")
	}
	if cfg.UpDelay < 0 || cfg.UpDelay > 60000 {
		return fmt.Errorf("上线延迟必须在 0-60000 毫秒之间，当前为 %d", cfg.UpDelay)
	}
	if cfg.DownDelay < 0 || cfg.DownDelay > 60000 {
		return fmt.Errorf("下线延迟必须在 0-60000 毫秒之间，当前为 %d", cfg.DownDelay)
	}

	if cfg.LACPRate != "" && cfg.LACPRate != model.LACPSlow && cfg.LACPRate != model.LACPFast {
		return fmt.Errorf("LACP 速率只能是 slow 或 fast，当前为 %s", cfg.LACPRate)
	}
	if cfg.LACPRate != "" && !cfg.Mode.SupportsLACP() {
		return fmt.Errorf("LACP 速率只在 802.3ad 模式下有效，当前模式为 %s", cfg.Mode)
	}
	if cfg.HashPolicy != "" {
		ok := false
		for _, p := range model.HashPolicies {
			if p == cfg.HashPolicy {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("不支持的哈希策略: %s", cfg.HashPolicy)
		}
		if !cfg.Mode.SupportsHashPolicy() {
			return fmt.Errorf("哈希策略只在 802.3ad / balance-xor 模式下有效，当前模式为 %s", cfg.Mode)
		}
	}
	if cfg.Primary != "" && !cfg.Mode.SupportsPrimary() {
		return fmt.Errorf("主网口只在 active-backup 模式下有效，当前模式为 %s", cfg.Mode)
	}
	if cfg.Primary != "" {
		found := false
		for _, s := range cfg.Slaves {
			if s == cfg.Primary {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("主网口 %s 不在成员口列表中", cfg.Primary)
		}
	}
	return nil
}

// Config 做一次完整校验，返回第一个错误。
func Config(cfg model.BondConfig) error {
	if err := Name(cfg.Name); err != nil {
		return err
	}
	if err := Slaves(cfg.Slaves); err != nil {
		return err
	}
	if err := ModeParams(cfg); err != nil {
		return err
	}
	if !cfg.DHCP {
		if err := IPv4(cfg.Address); err != nil {
			return fmt.Errorf("静态地址不合法: %v", err)
		}
		if err := PrefixLen(cfg.PrefixLength); err != nil {
			return err
		}
		if err := Gateway(cfg.Address, cfg.Gateway, cfg.PrefixLength); err != nil {
			return err
		}
		if err := DNS(cfg.DNSServers); err != nil {
			return err
		}
	}
	return nil
}
