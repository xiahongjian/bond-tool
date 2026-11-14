package inspect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bond-tool/internal/distro"
	"bond-tool/internal/runner"
)

type okRunner struct {
	fail bool
}

func (r okRunner) Run(context.Context, time.Duration, string, ...string) (runner.Result, error) {
	res := runner.Result{Command: "netplan", Stdout: "ok"}
	if r.fail {
		res.ExitCode = 1
		return res, &runner.Error{Result: res}
	}
	return res, nil
}

// buildRoot 构造 netplan 与 sysfs 目录。
func buildRoot(t *testing.T) distro.Paths {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{
		"etc/netplan",
		"sys/class/net/enp1s0/device",
		"sys/class/net/enp2s0/device",
		"proc/net/bonding",
	} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "sys", "class", "net", "bonding_masters"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	validNetplan := "network:\n  version: 2\n  ethernets:\n    enp1s0: {}\n"
	if err := os.WriteFile(filepath.Join(root, "etc", "netplan", "90-local.yaml"), []byte(validNetplan), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"enp1s0", "enp2s0"} {
		dir := filepath.Join(root, "sys", "class", "net", name)
		if err := os.WriteFile(filepath.Join(dir, "operstate"), []byte("up\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "carrier"), []byte("1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return distro.Paths{Root: root}
}

// TestDoctorNetplanFilesInvalid 覆盖 netplan 1.x「跳过损坏文件」带来的静默丢配置风险。
func TestDoctorNetplanFilesInvalid(t *testing.T) {
	paths := buildRoot(t)
	broken := "network:\n  version: 2\n   ethernets:\n  bad indent: [\n"
	if err := os.WriteFile(filepath.Join(paths.Root, "etc", "netplan", "70-broken.yaml"), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}

	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "ubuntu", VersionID: "24.04", Backend: distro.BackendNetplan},
		Runner: okRunner{},
	}
	checks := d.Run(context.Background())
	c := findCheck(checks, "netplan-files")
	if c.Status != StatusFail {
		t.Fatalf("损坏的 netplan 文件应判定失败: %+v", c)
	}
	if !strings.Contains(c.Message, "70-broken.yaml") {
		t.Errorf("应指出具体文件: %s", c.Message)
	}
	if c.Advice == "" {
		t.Error("应给出修复建议")
	}
	if !HasFailure(checks) {
		t.Error("HasFailure 应为 true")
	}
}

// TestDoctorBondingOptionsMaxBonds 覆盖 max_bonds 自动创建设备导致的「删不掉」。
func TestDoctorBondingOptionsMaxBonds(t *testing.T) {
	paths := buildRoot(t)
	dir := filepath.Join(paths.Root, "etc", "modprobe.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "# options bonding max_bonds=1\noptions bonding max_bonds=1 miimon=100\n"
	if err := os.WriteFile(filepath.Join(dir, "bonding.conf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg},
		Runner: okRunner{},
	}
	c := findCheck(d.Run(context.Background()), "bonding-options")
	if c.Status != StatusWarn {
		t.Fatalf("max_bonds>0 应告警: %+v", c)
	}
	if !strings.Contains(c.Message, "max_bonds=1") {
		t.Errorf("应指出具体配置: %s", c.Message)
	}
	if !strings.Contains(c.Advice, "ip link del") {
		t.Errorf("建议应包含清理命令: %s", c.Advice)
	}
}

func TestDoctorBondingOptionsClean(t *testing.T) {
	paths := buildRoot(t)
	dir := filepath.Join(paths.Root, "etc", "modprobe.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 注释掉的 max_bonds 与不含该参数的配置都应视为正常。
	content := "# options bonding max_bonds=1\noptions bonding miimon=100\n"
	if err := os.WriteFile(filepath.Join(dir, "bonding.conf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg},
		Runner: okRunner{},
	}
	if c := findCheck(d.Run(context.Background()), "bonding-options"); c.Status != StatusPass {
		t.Fatalf("未配置 max_bonds 应通过: %+v", c)
	}
}

func TestParseMaxBonds(t *testing.T) {
	cases := []struct {
		line string
		want int
		ok   bool
	}{
		{"options bonding max_bonds=1 miimon=100", 1, true},
		{`options bonding max_bonds="2"`, 2, true},
		{"options bonding miimon=100", 0, false},
		{"options bonding max_bonds=abc", 0, false},
	}
	for _, c := range cases {
		got, ok := parseMaxBonds(c.line)
		if ok != c.ok || got != c.want {
			t.Errorf("parseMaxBonds(%q) = (%d,%v)，期望 (%d,%v)", c.line, got, ok, c.want, c.ok)
		}
	}
}

func TestDoctorNetplanFilesSkipOnCentOS(t *testing.T) {
	paths := buildRoot(t)
	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg},
		Runner: okRunner{},
	}
	c := findCheck(d.Run(context.Background()), "netplan-files")
	if c.Status != StatusSkip {
		t.Fatalf("CentOS 应跳过 netplan 检查: %+v", c)
	}
}

func findCheck(checks []Check, id string) Check {
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	return Check{}
}

func TestDoctorAllPass(t *testing.T) {
	paths := buildRoot(t)
	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan},
		Runner: okRunner{},
	}
	checks := d.Run(context.Background())
	if len(checks) != 10 {
		t.Fatalf("应有 10 项检查，实际 %d", len(checks))
	}
	if HasFailure(checks) {
		for _, c := range checks {
			if c.Status == StatusFail {
				t.Errorf("检查项 %s 失败: %s", c.Title, c.Message)
			}
		}
	}
	if c := findCheck(checks, "interfaces"); c.Status != StatusPass {
		t.Errorf("网口检查应为通过: %+v", c)
	}
	if c := findCheck(checks, "syntax"); c.Status != StatusPass {
		t.Errorf("语法检查应为通过: %+v", c)
	}
	if c := findCheck(checks, "netplan-files"); c.Status != StatusPass {
		t.Errorf("netplan 文件检查应为通过: %+v", c)
	}
}

func TestDoctorMissingNetplanDir(t *testing.T) {
	paths := buildRoot(t)
	if err := os.RemoveAll(filepath.Join(paths.Root, "etc", "netplan")); err != nil {
		t.Fatal(err)
	}
	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "ubuntu", VersionID: "20.04", Backend: distro.BackendNetplan},
		Runner: okRunner{},
	}
	checks := d.Run(context.Background())
	if c := findCheck(checks, "services"); c.Status != StatusFail {
		t.Errorf("缺少 netplan 目录应失败: %+v", c)
	}
	if !HasFailure(checks) {
		t.Error("HasFailure 应为 true")
	}
}

func TestDoctorCloudInitWarning(t *testing.T) {
	paths := buildRoot(t)
	dir := filepath.Join(paths.Root, "etc", "cloud", "cloud.cfg.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "50-network-config.cfg"), []byte("network: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan},
		Runner: okRunner{},
	}
	checks := d.Run(context.Background())
	if c := findCheck(checks, "cloud-init"); c.Status != StatusWarn {
		t.Fatalf("应给出 cloud-init 警告: %+v", c)
	}
	if c := findCheck(checks, "cloud-init"); c.Advice == "" {
		t.Error("警告项应给出修复建议")
	}
}

func TestDoctorNetplanSyntaxFailure(t *testing.T) {
	paths := buildRoot(t)
	d := &Doctor{
		Paths:  paths,
		Distro: distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan},
		Runner: okRunner{fail: true},
	}
	checks := d.Run(context.Background())
	if c := findCheck(checks, "syntax"); c.Status != StatusFail {
		t.Fatalf("语法校验失败应标记失败: %+v", c)
	}
}

func TestIPConflictCheckWithoutArping(t *testing.T) {
	c := IPConflictCheck(context.Background(), nil, "enp1s0", "192.168.1.10")
	if c.Status != StatusSkip {
		t.Fatalf("缺少 arping 时应跳过: %+v", c)
	}
}

func TestStatusMarker(t *testing.T) {
	cases := map[Status]string{
		StatusPass: "[✓]",
		StatusWarn: "[!!]",
		StatusFail: "[×]",
		StatusSkip: "[-]",
	}
	for s, want := range cases {
		if got := s.Marker(); got != want {
			t.Errorf("Marker(%d) = %q, want %q", s, got, want)
		}
	}
}
