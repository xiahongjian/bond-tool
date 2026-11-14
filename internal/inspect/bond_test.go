package inspect

import (
	"os"
	"path/filepath"
	"testing"

	"bond-tool/internal/distro"
)

const sample8023ad = `Ethernet Channel Bonding Driver: v3.7.1 (April 27, 2011)

Bonding Mode: IEEE 802.3ad Dynamic link aggregation
Transmit Hash Policy: layer3+4 (1)
MII Status: up
MII Polling Interval (ms): 100
Up Delay (ms): 200
Down Delay (ms): 0

802.3ad info
LACP rate: fast
Min links: 0
Aggregator selection policy (ad_select): stable
System priority: 65535
System MAC address: aa:bb:cc:dd:ee:ff

Slave Interface: enp1s0
MII Status: up
Speed: 1000 Mbps
Duplex: full
Link Failure Count: 0
Permanent HW addr: aa:bb:cc:dd:ee:01
Slave queue ID: 0
Aggregator ID: 1

Slave Interface: enp2s0
MII Status: down
Speed: Unknown
Duplex: Unknown
Link Failure Count: 3
Permanent HW addr: aa:bb:cc:dd:ee:02
Slave queue ID: 0
Aggregator ID: 2
`

const sampleActiveBackup = `Ethernet Channel Bonding Driver: v3.7.1 (April 27, 2011)

Bonding Mode: fault-tolerance (active-backup)
Primary Slave: None
Currently Active Slave: eth0
MII Status: up
MII Polling Interval (ms): 100
Up Delay (ms): 0
Down Delay (ms): 0

Slave Interface: eth0
MII Status: up
Speed: 1000 Mbps
Duplex: full
Link Failure Count: 0
Permanent HW addr: 00:11:22:33:44:55
Slave queue ID: 0

Slave Interface: eth1
MII Status: up
Speed: 1000 Mbps
Duplex: full
Link Failure Count: 1
Permanent HW addr: 00:11:22:33:44:56
Slave queue ID: 0
`

func TestParseBond8023ad(t *testing.T) {
	b, err := ParseBond("bond0", sample8023ad)
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "bond0" {
		t.Errorf("Name = %q", b.Name)
	}
	if b.ModeName != "802.3ad" {
		t.Errorf("ModeName = %q, want 802.3ad", b.ModeName)
	}
	if b.MIIStatus != "up" || !b.Up() {
		t.Errorf("MIIStatus = %q", b.MIIStatus)
	}
	if b.MIIPollingInterval != 100 || b.UpDelay != 200 {
		t.Errorf("轮询/延迟解析错误: %+v", b)
	}
	if b.LACPRate != "fast" {
		t.Errorf("LACPRate = %q", b.LACPRate)
	}
	if b.TransmitHashPolicy != "layer3+4" {
		t.Errorf("HashPolicy = %q", b.TransmitHashPolicy)
	}
	if len(b.Slaves) != 2 {
		t.Fatalf("应解析 2 个成员口，实际 %d", len(b.Slaves))
	}
	if b.Slaves[0].Interface != "enp1s0" || b.Slaves[0].Speed != "1000 Mbps" || b.Slaves[0].Duplex != "full" {
		t.Errorf("成员口解析错误: %+v", b.Slaves[0])
	}
	if b.Slaves[1].Interface != "enp2s0" || b.Slaves[1].Up() {
		t.Errorf("第二个成员口应为 down: %+v", b.Slaves[1])
	}
	if b.Slaves[1].LinkFailureCount != 3 {
		t.Errorf("故障计数 = %d", b.Slaves[1].LinkFailureCount)
	}
	if b.Slaves[1].AggregatorID != "2" {
		t.Errorf("聚合器 ID = %q", b.Slaves[1].AggregatorID)
	}
	if b.HealthySlaves() != 1 {
		t.Errorf("HealthySlaves = %d", b.HealthySlaves())
	}
}

func TestParseBondActiveBackup(t *testing.T) {
	b, err := ParseBond("bond1", sampleActiveBackup)
	if err != nil {
		t.Fatal(err)
	}
	if b.ModeName != "active-backup" {
		t.Errorf("ModeName = %q", b.ModeName)
	}
	if len(b.Slaves) != 2 || b.HealthySlaves() != 2 {
		t.Errorf("成员口解析错误: %+v", b.Slaves)
	}
}

func TestParseBondInvalid(t *testing.T) {
	if _, err := ParseBond("x", "garbage without fields\n"); err == nil {
		t.Fatal("缺少 Bonding Mode 时应报错")
	}
}

func TestNormalizeMode(t *testing.T) {
	cases := map[string]string{
		"IEEE 802.3ad Dynamic link aggregation": "802.3ad",
		"fault-tolerance (active-backup)":       "active-backup",
		"load balancing (round-robin)":          "balance-rr",
		"load balancing (xor)":                  "balance-xor",
		"fault-tolerance (broadcast)":           "broadcast",
		"transmit load balancing":               "balance-tlb",
		"adaptive load balancing":               "balance-alb",
		"unknown mode":                          "unknown mode",
	}
	for in, want := range cases {
		if got := normalizeMode(in); got != want {
			t.Errorf("normalizeMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListBonds(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "proc", "net", "bonding")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bond0"), []byte(sample8023ad), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bond1"), []byte(sampleActiveBackup), 0o644); err != nil {
		t.Fatal(err)
	}

	bonds, err := ListBonds(distro.Paths{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(bonds) != 2 || bonds[0].Name != "bond0" || bonds[1].Name != "bond1" {
		t.Fatalf("应返回两个 Bond: %+v", bonds)
	}

	if _, err := FindBond(distro.Paths{Root: root}, "bond0"); err != nil {
		t.Fatal(err)
	}
	if _, err := FindBond(distro.Paths{Root: root}, "bond9"); err == nil {
		t.Fatal("不存在的 Bond 应报错")
	}
}

func TestListBondsMissingDir(t *testing.T) {
	bonds, err := ListBonds(distro.Paths{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("目录缺失不应报错: %v", err)
	}
	if len(bonds) != 0 {
		t.Fatalf("应返回空列表: %+v", bonds)
	}
}
