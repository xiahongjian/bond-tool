package render

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"bond-tool/internal/distro"
	"bond-tool/internal/model"
)

var update = flag.Bool("update", false, "更新 golden 文件")

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	full := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("读取 golden 文件 %s 失败（可加 -update 生成）: %v", name, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("输出与 golden 文件 %s 不一致\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func newCentOS(t *testing.T) Renderer {
	t.Helper()
	r, err := New(distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg}, distro.Paths{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newUbuntu(t *testing.T) Renderer {
	t.Helper()
	r, err := New(distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan}, distro.Paths{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func defaultStaticConfig() model.BondConfig {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	cfg.Mode = model.Mode8023AD
	cfg.MIIMonitor = 100
	cfg.LACPRate = model.LACPFast
	cfg.HashPolicy = "layer3+4"
	cfg.UpDelay = 200
	cfg.DHCP = false
	cfg.Address = "192.168.1.10"
	cfg.PrefixLength = 24
	cfg.Gateway = "192.168.1.1"
	cfg.DNSServers = []string{"8.8.8.8", "1.1.1.1"}
	return cfg
}

func TestNewUnsupportedBackend(t *testing.T) {
	if _, err := New(distro.Distro{ID: "debian", Backend: ""}, distro.Paths{}); err == nil {
		t.Fatal("未知后端应返回错误")
	}
}

func TestCentOSBondDhcp(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}

	artifacts, err := newCentOS(t).Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 3 {
		t.Fatalf("应生成 1 个 bond 文件与 2 个 slave 文件，实际 %d", len(artifacts))
	}

	bond := artifacts[0]
	if bond.Path != "/etc/sysconfig/network-scripts/ifcfg-bond0" {
		t.Fatalf("路径不符: %s", bond.Path)
	}
	if bond.Mode != 0o644 {
		t.Fatalf("ifcfg 权限应为 0644，实际 %o", bond.Mode)
	}
	assertGolden(t, "centos7_bond0_dhcp.ifcfg", bond.Content)

	got := string(bond.Content)
	for _, want := range []string{
		"BONDING_OPTS=\"mode=active-backup miimon=100\"",
		"BOOTPROTO=dhcp",
		"NM_CONTROLLED=no",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少关键行 %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "IPADDR") {
		t.Error("DHCP 模式不应出现 IPADDR")
	}

	slave := artifacts[1]
	if slave.Path != "/etc/sysconfig/network-scripts/ifcfg-enp1s0" {
		t.Fatalf("成员口路径不符: %s", slave.Path)
	}
	assertGolden(t, "centos7_enp1s0_slave.ifcfg", slave.Content)
}

func TestCentOSBond8023adStatic(t *testing.T) {
	cfg := defaultStaticConfig()

	artifacts, err := newCentOS(t).Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bond := artifacts[0]
	assertGolden(t, "centos7_bond0_8023ad.ifcfg", bond.Content)

	got := string(bond.Content)
	for _, want := range []string{
		"BONDING_OPTS=\"mode=802.3ad miimon=100 lacp_rate=fast xmit_hash_policy=layer3+4 updelay=200\"",
		"BOOTPROTO=static",
		"IPADDR=192.168.1.10",
		"PREFIX=24",
		"GATEWAY=192.168.1.1",
		"DNS1=8.8.8.8",
		"DNS2=1.1.1.1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少关键行 %q\n%s", want, got)
		}
	}
}

func TestCentOSPrimaryOnlyInActiveBackup(t *testing.T) {
	cfg := defaultStaticConfig()
	cfg.Mode = model.ModeBalanceXOR
	cfg.LACPRate = ""
	cfg.Primary = "enp1s0"
	cfg.HashPolicy = "layer2"
	artifacts, err := newCentOS(t).Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(artifacts[0].Content), "primary=") {
		t.Error("balance-xor 不应输出 primary")
	}
	if strings.Contains(string(artifacts[0].Content), "lacp_rate=") {
		t.Error("balance-xor 不应输出 lacp_rate")
	}
}

func TestCentOSDelete(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}

	originals := map[string][]byte{
		"/etc/sysconfig/network-scripts/ifcfg-enp1s0": []byte("DEVICE=enp1s0\nBOOTPROTO=dhcp\n"),
	}
	artifacts, err := newCentOS(t).RenderDelete(cfg, originals)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 3 {
		t.Fatalf("应返回 3 个产物，实际 %d", len(artifacts))
	}
	if !artifacts[0].Delete {
		t.Error("bond 配置应标记删除")
	}
	if got := string(artifacts[1].Content); got != "DEVICE=enp1s0\nBOOTPROTO=dhcp\n" {
		t.Errorf("成员口应还原为原始内容，实际 %q", got)
	}
	neutral := string(artifacts[2].Content)
	if strings.Contains(neutral, "MASTER=") || strings.Contains(neutral, "SLAVE=yes") {
		t.Errorf("无备份时应写入中性配置，实际 %q", neutral)
	}
	if !strings.Contains(neutral, "DEVICE=enp2s0") {
		t.Errorf("中性配置应包含 DEVICE，实际 %q", neutral)
	}
}

func TestUbuntuRender8023adStatic(t *testing.T) {
	cfg := defaultStaticConfig()

	artifacts, err := newUbuntu(t).Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("netplan 只应生成一个文件，实际 %d", len(artifacts))
	}
	art := artifacts[0]
	if art.Path != "/etc/netplan/60-bond-bond0.yaml" {
		t.Fatalf("路径不符: %s", art.Path)
	}
	if art.Mode != 0o600 {
		t.Fatalf("netplan 权限必须为 0600，实际 %o", art.Mode)
	}
	assertGolden(t, "ubuntu_bond0_8023ad.yaml", art.Content)

	var doc netplanDoc
	if err := yaml.Unmarshal(art.Content, &doc); err != nil {
		t.Fatalf("生成的 YAML 无法解析: %v\n%s", err, art.Content)
	}
	net := doc.Network
	if net.Version != 2 {
		t.Errorf("version 应为 2，实际 %d", net.Version)
	}
	if net.Renderer != "networkd" {
		t.Errorf("renderer 应为 networkd，实际 %q", net.Renderer)
	}
	bond, ok := net.Bonds["bond0"]
	if !ok {
		t.Fatal("缺少 bonds.bond0")
	}
	if bond.Parameters.Mode != "802.3ad" {
		t.Errorf("mode 应为语义化字符串 802.3ad，实际 %q", bond.Parameters.Mode)
	}
	if bond.Parameters.MIIMonitorInterval == nil || *bond.Parameters.MIIMonitorInterval != 100 {
		t.Errorf("mii-monitor-interval 应为 100")
	}
	if bond.Parameters.LACPRate != "fast" {
		t.Errorf("lacp-rate 应为 fast，实际 %q", bond.Parameters.LACPRate)
	}
	if bond.Parameters.TransmitHashPolicy != "layer3+4" {
		t.Errorf("transmit-hash-policy 不符: %q", bond.Parameters.TransmitHashPolicy)
	}
	if len(bond.Interfaces) != 2 {
		t.Errorf("interfaces 应有 2 个成员口，实际 %v", bond.Interfaces)
	}
	if _, ok := net.Ethernets["enp1s0"]; !ok {
		t.Error("ethernets 应声明成员口")
	}
	if len(bond.Addresses) != 1 || bond.Addresses[0] != "192.168.1.10/24" {
		t.Errorf("addresses 不符: %v", bond.Addresses)
	}
	if len(bond.Routes) != 1 || bond.Routes[0].To != "0.0.0.0/0" || bond.Routes[0].Via != "192.168.1.1" {
		t.Errorf("routes 不符: %+v", bond.Routes)
	}
	if bond.Nameservers == nil || len(bond.Nameservers.Addresses) != 2 {
		t.Errorf("nameservers 不符: %+v", bond.Nameservers)
	}
	if bond.DHCP4 {
		t.Error("静态模式不应开启 dhcp4")
	}
}

func TestUbuntuRenderDhcp(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}

	artifacts, err := newUbuntu(t).Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	content := artifacts[0].Content
	assertGolden(t, "ubuntu_bond0_dhcp.yaml", content)

	var doc netplanDoc
	if err := yaml.Unmarshal(content, &doc); err != nil {
		t.Fatal(err)
	}
	bond := doc.Network.Bonds["bond0"]
	if !bond.DHCP4 {
		t.Error("DHCP 模式应开启 dhcp4")
	}
	if len(bond.Addresses) != 0 || len(bond.Routes) != 0 {
		t.Error("DHCP 模式不应包含 addresses/routes")
	}
	if strings.Contains(string(content), "gateway4") {
		t.Error("不应使用已废弃的 gateway4")
	}
}

func TestUbuntuDelete(t *testing.T) {
	cfg := model.DefaultConfig()
	artifacts, err := newUbuntu(t).RenderDelete(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 || !artifacts[0].Delete {
		t.Fatalf("应返回单个删除产物，实际 %+v", artifacts)
	}
}

func TestCommands(t *testing.T) {
	c := newCentOS(t)
	if got := c.ApplyCmds(); len(got) != 1 || strings.Join(got[0], " ") != "systemctl restart network" {
		t.Errorf("CentOS 生效命令不符: %v", got)
	}
	if got := c.PrecheckCmds(); len(got) != 0 {
		t.Errorf("CentOS 不应有额外校验命令: %v", got)
	}

	u := newUbuntu(t)
	if got := u.ApplyCmds(); len(got) != 1 || strings.Join(got[0], " ") != "netplan apply" {
		t.Errorf("Ubuntu 生效命令不符: %v", got)
	}
	if got := u.PrecheckCmds(); len(got) != 1 || strings.Join(got[0], " ") != "netplan generate" {
		t.Errorf("Ubuntu 校验命令不符: %v", got)
	}
}

func TestBackupPaths(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}

	got := newCentOS(t).BackupPaths(cfg)
	want := []string{
		"/etc/sysconfig/network-scripts/ifcfg-bond0",
		"/etc/sysconfig/network-scripts/ifcfg-enp1s0",
		"/etc/sysconfig/network-scripts/ifcfg-enp2s0",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("备份路径不符: %v", got)
	}

	got = newUbuntu(t).BackupPaths(cfg)
	if len(got) != 1 || got[0] != "/etc/netplan/60-bond-bond0.yaml" {
		t.Errorf("Ubuntu 备份路径不符: %v", got)
	}
}
