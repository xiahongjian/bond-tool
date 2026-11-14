package validate

import (
	"testing"

	"bond-tool/internal/model"
)

func TestName(t *testing.T) {
	valid := []string{"bond0", "bond-1", "bond_2", "b0"}
	for _, name := range valid {
		if err := Name(name); err != nil {
			t.Errorf("Name(%q) 应为合法: %v", name, err)
		}
	}
	invalid := []string{"", "bond 0", "bond/0", ".", "..", "abcdefghijklmnop"}
	for _, name := range invalid {
		if err := Name(name); err == nil {
			t.Errorf("Name(%q) 应为非法", name)
		}
	}
}

func TestSlaves(t *testing.T) {
	if err := Slaves([]string{"enp1s0"}); err == nil {
		t.Error("单个网口应被拒绝")
	}
	if err := Slaves([]string{"enp1s0", "enp1s0"}); err == nil {
		t.Error("重复网口应被拒绝")
	}
	if err := Slaves([]string{"enp1s0", "enp2s0", "eno1"}); err != nil {
		t.Errorf("三个网口应合法: %v", err)
	}
	if err := Slaves([]string{"enp1s0", "bad/name"}); err == nil {
		t.Error("非法网口名应被拒绝")
	}
}

func TestIPv4(t *testing.T) {
	for _, ip := range []string{"192.168.1.10", "10.0.0.1", "172.16.0.1"} {
		if err := IPv4(ip); err != nil {
			t.Errorf("IPv4(%q) 应为合法: %v", ip, err)
		}
	}
	for _, ip := range []string{"", "192.168.1.256", "abc", "127.0.0.1", "0.0.0.0", "::1"} {
		if err := IPv4(ip); err == nil {
			t.Errorf("IPv4(%q) 应为非法", ip)
		}
	}
}

func TestPrefixLen(t *testing.T) {
	for _, n := range []int{1, 24, 30, 32} {
		if err := PrefixLen(n); err != nil {
			t.Errorf("PrefixLen(%d) 应为合法: %v", n, err)
		}
	}
	for _, n := range []int{0, -1, 33} {
		if err := PrefixLen(n); err == nil {
			t.Errorf("PrefixLen(%d) 应为非法", n)
		}
	}
}

func TestGatewaySameSubnet(t *testing.T) {
	if err := Gateway("192.168.1.10", "192.168.1.1", 24); err != nil {
		t.Errorf("同网段网关应合法: %v", err)
	}
	if err := Gateway("192.168.1.10", "192.168.2.1", 24); err == nil {
		t.Error("跨网段网关应被拒绝")
	}
	if err := Gateway("192.168.1.10", "", 24); err != nil {
		t.Errorf("空网关应合法: %v", err)
	}
	if err := Gateway("192.168.1.10", "not-an-ip", 24); err == nil {
		t.Error("非法网关应被拒绝")
	}
}

func TestDNS(t *testing.T) {
	if err := DNS(nil); err != nil {
		t.Errorf("空 DNS 应合法: %v", err)
	}
	if err := DNS([]string{"8.8.8.8", "1.1.1.1"}); err != nil {
		t.Errorf("两个 DNS 应合法: %v", err)
	}
	if err := DNS([]string{"a.b.c.d"}); err == nil {
		t.Error("非法 DNS 应被拒绝")
	}
	if err := DNS([]string{"8.8.8.8", "8.8.4.4", "1.1.1.1", "9.9.9.9"}); err == nil {
		t.Error("超过三个 DNS 应被拒绝")
	}
}

func TestModeParams(t *testing.T) {
	base := model.DefaultConfig()
	base.Slaves = []string{"enp1s0", "enp2s0"}
	if err := ModeParams(base); err != nil {
		t.Fatalf("默认配置应合法: %v", err)
	}

	lacp := base.Clone()
	lacp.Mode = model.Mode8023AD
	lacp.LACPRate = model.LACPFast
	lacp.HashPolicy = "layer3+4"
	if err := ModeParams(lacp); err != nil {
		t.Fatalf("802.3ad 带 LACP 参数应合法: %v", err)
	}

	badLACP := base.Clone()
	badLACP.LACPRate = model.LACPFast
	if err := ModeParams(badLACP); err == nil {
		t.Error("非 802.3ad 配置 LACP 速率应被拒绝")
	}

	badHash := base.Clone()
	badHash.HashPolicy = "layer2"
	if err := ModeParams(badHash); err == nil {
		t.Error("active-backup 配置哈希策略应被拒绝")
	}

	primary := base.Clone()
	primary.Primary = "enp1s0"
	if err := ModeParams(primary); err != nil {
		t.Errorf("active-backup 指定主网口应合法: %v", err)
	}

	badPrimary := base.Clone()
	badPrimary.Primary = "enp9s0"
	if err := ModeParams(badPrimary); err == nil {
		t.Error("主网口不在成员口列表应被拒绝")
	}

	xorPrimary := base.Clone()
	xorPrimary.Mode = model.ModeBalanceXOR
	xorPrimary.Primary = "enp1s0"
	if err := ModeParams(xorPrimary); err == nil {
		t.Error("balance-xor 指定主网口应被拒绝")
	}

	badMII := base.Clone()
	badMII.MIIMonitor = 5
	if err := ModeParams(badMII); err == nil {
		t.Error("miimon 小于 10 应被拒绝")
	}
}

func TestConfigStatic(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	cfg.DHCP = false
	cfg.Address = "192.168.1.10"
	cfg.PrefixLength = 24
	cfg.Gateway = "192.168.1.1"
	cfg.DNSServers = []string{"8.8.8.8"}
	if err := Config(cfg); err != nil {
		t.Fatalf("静态配置应合法: %v", err)
	}

	cfg.Gateway = "10.0.0.1"
	if err := Config(cfg); err == nil {
		t.Error("跨网段网关应被拒绝")
	}

	cfg.Gateway = ""
	cfg.Address = ""
	if err := Config(cfg); err == nil {
		t.Error("静态模式下空地址应被拒绝")
	}
}

func TestParseMode(t *testing.T) {
	for input, want := range map[string]model.BondMode{
		"4":             model.Mode8023AD,
		"802.3ad":       model.Mode8023AD,
		"ACTIVE-BACKUP": model.ModeActiveBackup,
		"1":             model.ModeActiveBackup,
	} {
		got, err := model.ParseMode(input)
		if err != nil || got != want {
			t.Errorf("ParseMode(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
	if _, err := model.ParseMode("9"); err == nil {
		t.Error("非法编号应报错")
	}
	if _, err := model.ParseMode("foo"); err == nil {
		t.Error("非法名称应报错")
	}
}
