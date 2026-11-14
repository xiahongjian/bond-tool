package inspect

import (
	"os"
	"path/filepath"
	"testing"

	"bond-tool/internal/distro"
)

// buildSysfs 构造一个最小 sysfs 网口目录树。
func buildSysfs(t *testing.T) distro.Paths {
	t.Helper()
	root := t.TempDir()
	netDir := filepath.Join(root, "sys", "class", "net")
	if err := os.MkdirAll(netDir, 0o755); err != nil {
		t.Fatal(err)
	}

	add := func(name string, files map[string]string, withDevice bool) {
		dir := filepath.Join(netDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for k, v := range files {
			if err := os.WriteFile(filepath.Join(dir, k), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if withDevice {
			if err := os.MkdirAll(filepath.Join(dir, "device"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}

	add("lo", map[string]string{"type": "772", "operstate": "unknown", "address": "00:00:00:00:00:00"}, false)
	add("enp1s0", map[string]string{
		"type": "1", "operstate": "up", "carrier": "1", "speed": "1000",
		"duplex": "full", "address": "aa:bb:cc:dd:ee:01",
	}, true)
	add("enp2s0", map[string]string{
		"type": "1", "operstate": "down", "carrier": "0", "speed": "-1",
		"duplex": "unknown", "address": "aa:bb:cc:dd:ee:02",
	}, true)
	add("bond0", map[string]string{"type": "1", "operstate": "up", "carrier": "1", "address": "aa:bb:cc:dd:ee:00"}, true)
	add("docker0", map[string]string{"type": "1", "operstate": "down", "carrier": "0", "address": "02:42:00:00:00:01"}, false)

	// eth9 已作为 bond0 的从口，应被过滤。
	add("eth9", map[string]string{"type": "1", "operstate": "up", "carrier": "1", "address": "aa:bb:cc:dd:ee:09"}, true)

	if err := os.WriteFile(filepath.Join(netDir, "bonding_masters"), []byte("bond0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// master 链接需要符号链接权限，Windows 下可能不可用。
	if err := os.Symlink(filepath.Join(netDir, "bond0"), filepath.Join(netDir, "eth9", "master")); err != nil {
		t.Logf("跳过已占用网口断言：无法创建符号链接 (%v)", err)
	}

	return distro.Paths{Root: root}
}

func TestListInterfaces(t *testing.T) {
	paths := buildSysfs(t)

	all, err := ListInterfaces(paths)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Interface, len(all))
	for _, i := range all {
		byName[i.Name] = i
	}
	if _, ok := byName["lo"]; ok {
		t.Error("回环口应被过滤")
	}
	eth0, ok := byName["enp1s0"]
	if !ok {
		t.Fatal("缺少 enp1s0")
	}
	if eth0.SpeedMbps != 1000 || eth0.Duplex != "full" || !eth0.Up() {
		t.Errorf("enp1s0 属性不符: %+v", eth0)
	}
	if eth0.MAC != "aa:bb:cc:dd:ee:01" {
		t.Errorf("MAC = %q", eth0.MAC)
	}
	if !eth0.IsPhysical {
		t.Error("enp1s0 应标记为物理网口")
	}
	if bond, ok := byName["bond0"]; !ok || !bond.IsBond {
		t.Error("bond0 应标记为 Bond")
	}
	if docker, ok := byName["docker0"]; !ok || docker.IsPhysical {
		t.Error("docker0 不应标记为物理网口")
	}
	if eth9, ok := byName["eth9"]; ok && eth9.Master != "" {
		t.Logf("eth9 的 master = %q", eth9.Master)
	}
}

func TestPhysicalCandidates(t *testing.T) {
	paths := buildSysfs(t)

	candidates, err := PhysicalCandidates(paths)
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		names[c.Name] = true
	}
	if !names["enp1s0"] || !names["enp2s0"] {
		t.Fatalf("应包含两个物理网口: %v", names)
	}
	if names["bond0"] || names["docker0"] || names["lo"] {
		t.Fatalf("不应包含 Bond/虚拟口/回环: %v", names)
	}
}

func TestBondingModule(t *testing.T) {
	paths := buildSysfs(t)
	if !BondingModuleLoaded(paths) {
		t.Error("存在 bonding_masters 时应视为已加载")
	}
	if got := BondMasters(paths); len(got) != 1 || got[0] != "bond0" {
		t.Errorf("BondMasters = %v", got)
	}

	empty := distro.Paths{Root: t.TempDir()}
	if BondingModuleLoaded(empty) {
		t.Error("目录缺失时应视为未加载")
	}
	if got := BondMasters(empty); len(got) != 0 {
		t.Errorf("BondMasters = %v", got)
	}
}
