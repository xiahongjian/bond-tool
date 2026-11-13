package inspect

import (
	"context"
	"os"
	"path/filepath"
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
	if len(checks) != 8 {
		t.Fatalf("应有 8 项检查，实际 %d", len(checks))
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
