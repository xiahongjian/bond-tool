// Package inspect 读取 sysfs 与 /proc 中的网络信息，并提供诊断检查。
package inspect

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"bond-tool/internal/distro"
	"bond-tool/internal/validate"
)

// Interface 描述一个网络接口。
type Interface struct {
	Name      string
	MAC       string
	OperState string
	Carrier   bool
	SpeedMbps int
	Duplex    string
	Driver    string
	// Master 非空表示该接口已被其它设备占用（如已加入某个 Bond 或网桥）。
	Master string
	IsBond bool
	// IsPhysical 表示存在 device 目录，通常是真实网卡或 SR-IOV VF。
	IsPhysical bool
	// Addrs 是该接口当前配置的地址。
	Addrs []string
}

// Up 表示链路是否为 up 且有载波。
func (i Interface) Up() bool { return i.OperState == "up" && i.Carrier }

// BondMasters 读取 /sys/class/net/bonding_masters，返回当前 Bond 名称列表。
// 内核未加载 bonding 模块时返回空列表。
func BondMasters(paths distro.Paths) []string {
	data, err := os.ReadFile(filepath.Join(paths.HostSysClassNet(), "bonding_masters"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(data))
}

// BondingModuleLoaded 表示 bonding 模块是否已加载。
func BondingModuleLoaded(paths distro.Paths) bool {
	_, err := os.Stat(filepath.Join(paths.HostSysClassNet(), "bonding_masters"))
	return err == nil
}

// ListInterfaces 枚举所有以太网接口。
func ListInterfaces(paths distro.Paths) ([]Interface, error) {
	root := paths.HostSysClassNet()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", paths.SysClassNet(), err)
	}

	bonds := make(map[string]struct{})
	for _, name := range BondMasters(paths) {
		bonds[name] = struct{}{}
	}

	addrs := interfaceAddrs(paths)

	var out []Interface
	for _, entry := range entries {
		name := entry.Name()
		if name == "lo" || name == "bonding_masters" || name == "bonding_slave" {
			continue
		}
		if validate.InterfaceName(name) != nil {
			continue
		}
		dir := filepath.Join(root, name)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}

		iface := Interface{Name: name}
		iface.MAC = readTrim(filepath.Join(dir, "address"))
		iface.OperState = readTrim(filepath.Join(dir, "operstate"))
		iface.Carrier = readTrim(filepath.Join(dir, "carrier")) == "1"
		iface.Duplex = readTrim(filepath.Join(dir, "duplex"))
		iface.SpeedMbps = parseInt(readTrim(filepath.Join(dir, "speed")))
		iface.Master = readLinkBase(filepath.Join(dir, "master"))
		if _, ok := bonds[name]; ok {
			iface.IsBond = true
		}
		if info, err := os.Stat(filepath.Join(dir, "device")); err == nil && info.IsDir() {
			iface.IsPhysical = true
		}
		iface.Driver = readLinkBase(filepath.Join(dir, "device", "driver"))
		iface.Addrs = addrs[name]
		out = append(out, iface)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// PhysicalCandidates 返回可以加入 Bond 的物理网口：
// 排除回环、已占用、虚拟接口与 Bond 本身。
func PhysicalCandidates(paths distro.Paths) ([]Interface, error) {
	all, err := ListInterfaces(paths)
	if err != nil {
		return nil, err
	}
	var out []Interface
	for _, i := range all {
		if i.IsBond || i.Master != "" || !i.IsPhysical {
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func parseInt(s string) int {
	// sysfs 中 speed 可能是 -1 或 "unknown"。
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func readLinkBase(path string) string {
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}

// interfaceAddrs 从标准库获取各接口的地址。
// 测试注入 Root 时跳过（此时不应读取宿主机的真实网卡）。
func interfaceAddrs(paths distro.Paths) map[string][]string {
	out := make(map[string][]string)
	if paths.Root != "" {
		return out
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				out[iface.Name] = append(out[iface.Name], a.String())
			}
		}
	}
	return out
}
