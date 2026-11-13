package inspect

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"bond-tool/internal/distro"
)

// BondSlave 是 /proc/net/bonding 中的一个成员口。
type BondSlave struct {
	Interface        string
	MIIStatus        string
	Speed            string
	Duplex           string
	LinkFailureCount int
	AggregatorID     string
	PermanentHWAddr  string
	SlaveQueueID     int
}

// Up 表示成员口链路正常。
func (s BondSlave) Up() bool { return s.MIIStatus == "up" }

// Bond 是 /proc/net/bonding/<name> 的解析结果。
type Bond struct {
	Name               string
	Mode               string
	ModeName           string
	TransmitHashPolicy string
	MIIStatus          string
	MIIPollingInterval int
	UpDelay            int
	DownDelay          int
	LACPRate           string
	MinLinks           int
	Slaves             []BondSlave
}

// Up 表示 Bond 整体链路正常。
func (b Bond) Up() bool { return b.MIIStatus == "up" }

// HealthySlaves 返回链路正常的成员口数量。
func (b Bond) HealthySlaves() int {
	n := 0
	for _, s := range b.Slaves {
		if s.Up() {
			n++
		}
	}
	return n
}

// ListBonds 读取 /proc/net/bonding 下的全部 Bond。
func ListBonds(paths distro.Paths) ([]Bond, error) {
	dir := paths.HostProcBonding()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", paths.ProcBonding(), err)
	}

	var bonds []Bond
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		bond, err := ParseBond(e.Name(), string(data))
		if err != nil {
			continue
		}
		bonds = append(bonds, bond)
	}
	sort.Slice(bonds, func(i, j int) bool { return bonds[i].Name < bonds[j].Name })
	return bonds, nil
}

// FindBond 按名称查找 Bond。
func FindBond(paths distro.Paths, name string) (Bond, error) {
	data, err := os.ReadFile(filepath.Join(paths.HostProcBonding(), name))
	if err != nil {
		return Bond{}, fmt.Errorf("找不到 Bond 接口 %s", name)
	}
	return ParseBond(name, string(data))
}

// ParseBond 解析 /proc/net/bonding 内容。
func ParseBond(name, content string) (Bond, error) {
	bond := Bond{Name: name}
	var current *BondSlave

	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "Slave Interface:") {
			bond.Slaves = append(bond.Slaves, BondSlave{
				Interface: strings.TrimSpace(strings.TrimPrefix(line, "Slave Interface:")),
			})
			current = &bond.Slaves[len(bond.Slaves)-1]
			continue
		}

		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)

		if current != nil {
			switch key {
			case "MII Status":
				current.MIIStatus = value
			case "Speed":
				current.Speed = value
			case "Duplex":
				current.Duplex = value
			case "Link Failure Count":
				current.LinkFailureCount = atoiSafe(value)
			case "Aggregator ID":
				current.AggregatorID = value
			case "Permanent HW addr":
				current.PermanentHWAddr = value
			case "Slave queue ID":
				current.SlaveQueueID = atoiSafe(value)
			}
			continue
		}

		switch key {
		case "Bonding Mode":
			bond.Mode = value
			bond.ModeName = normalizeMode(value)
		case "Transmit Hash Policy":
			bond.TransmitHashPolicy = strings.Fields(value)[0]
		case "MII Status":
			bond.MIIStatus = value
		case "MII Polling Interval (ms)":
			bond.MIIPollingInterval = atoiSafe(value)
		case "Up Delay (ms)":
			bond.UpDelay = atoiSafe(value)
		case "Down Delay (ms)":
			bond.DownDelay = atoiSafe(value)
		case "LACP rate":
			bond.LACPRate = value
		case "Min links":
			bond.MinLinks = atoiSafe(value)
		}
	}

	if bond.Mode == "" {
		return Bond{}, fmt.Errorf("无法解析 Bond %s 的模式信息", name)
	}
	return bond, nil
}

// normalizeMode 把内核输出映射为语义化模式名。
func normalizeMode(raw string) string {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "802.3ad"):
		return "802.3ad"
	// broadcast 必须先于 fault-tolerance 判断，
	// 因为内核输出为 "fault-tolerance (broadcast)"。
	case strings.Contains(s, "broadcast"):
		return "broadcast"
	case strings.Contains(s, "active-backup"), strings.Contains(s, "fault-tolerance"):
		return "active-backup"
	case strings.Contains(s, "round-robin"):
		return "balance-rr"
	case strings.Contains(s, "xor"):
		return "balance-xor"
	case strings.Contains(s, "adaptive load balancing"), strings.Contains(s, "alb"):
		return "balance-alb"
	case strings.Contains(s, "transmit load balancing"), strings.Contains(s, "tlb"):
		return "balance-tlb"
	default:
		return raw
	}
}

func atoiSafe(s string) int {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0
	}
	return n
}
