package apply

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/model"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
)

type fakeRunner struct {
	calls        []string
	failContains string
	// failStderr 是失败时返回的 stderr，默认为 "fake failure"。
	failStderr string
	// failOnce 为 true 时只让第一次匹配的命令失败，便于验证回滚后的重新生效。
	failOnce bool
	failed   bool
}

func (f *fakeRunner) Run(_ context.Context, _ time.Duration, name string, args ...string) (runner.Result, error) {
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.calls = append(f.calls, line)
	res := runner.Result{Command: name, Args: args, Stdout: "ok"}
	if f.failContains != "" && strings.Contains(line, f.failContains) && (!f.failOnce || !f.failed) {
		f.failed = true
		res.ExitCode = 1
		res.Stdout = ""
		res.Stderr = f.failStderr
		if res.Stderr == "" {
			res.Stderr = "fake failure"
		}
		return res, &runner.Error{Result: res}
	}
	return res, nil
}

func (f *fakeRunner) called(pattern string) bool {
	for _, c := range f.calls {
		if strings.Contains(c, pattern) {
			return true
		}
	}
	return false
}

type env struct {
	paths  distro.Paths
	distro distro.Distro
	store  *backup.Store
	runner *fakeRunner
	root   string
}

func newEnv(t *testing.T) env {
	t.Helper()
	root := t.TempDir()
	paths := distro.Paths{Root: root}
	d := distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan}
	return env{
		paths:  paths,
		distro: d,
		store:  backup.NewStore(paths.HostBackupDir(), paths.Host, "test"),
		runner: &fakeRunner{},
		root:   root,
	}
}

func (e env) deps() Deps {
	return Deps{Paths: e.paths, Runner: e.runner, Store: e.store}
}

func staticConfig() model.BondConfig {
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	cfg.Mode = model.Mode8023AD
	cfg.LACPRate = model.LACPFast
	cfg.DHCP = false
	cfg.Address = "192.168.1.10"
	cfg.PrefixLength = 24
	cfg.Gateway = "192.168.1.1"
	cfg.DNSServers = []string{"8.8.8.8"}
	return cfg
}

func hostPath(root, logical string) string {
	return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(logical, "/")))
}

func TestCreateWritesFilesAtomically(t *testing.T) {
	e := newEnv(t)
	r, err := render.New(e.distro, e.paths)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.BuildDiffs(e.paths); err != nil {
		t.Fatal(err)
	}
	if len(plan.Diffs) != 1 || !plan.Diffs[0].IsNew {
		t.Fatalf("新文件应标记 IsNew: %+v", plan.Diffs)
	}

	res, err := Execute(context.Background(), e.deps(), plan, Options{SkipVerify: true})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !res.Applied {
		t.Error("应标记为已生效")
	}
	if res.SnapshotID == "" {
		t.Error("应生成快照 ID")
	}
	if res.DryRun {
		t.Error("非 dry-run 不应标记 DryRun")
	}
	if !e.runner.called("netplan generate") || !e.runner.called("netplan apply") {
		t.Errorf("应执行预校验与生效命令，实际 %v", e.runner.calls)
	}

	host := hostPath(e.root, "/etc/netplan/60-bond-bond0.yaml")
	data, err := os.ReadFile(host)
	if err != nil {
		t.Fatalf("目标文件未生成: %v", err)
	}
	if !strings.Contains(string(data), "mode: 802.3ad") {
		t.Errorf("文件内容不符:\n%s", data)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(host)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("netplan 权限应为 0600，实际 %o", info.Mode().Perm())
		}
	}

	m, err := e.store.Load(res.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Result != backup.ResultSuccess {
		t.Errorf("快照结果应为 success，实际 %q", m.Result)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)
	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}

	res, err := Execute(context.Background(), e.deps(), plan, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.Applied {
		t.Fatalf("dry-run 结果不符: %+v", res)
	}
	if _, err := os.Stat(hostPath(e.root, "/etc/netplan/60-bond-bond0.yaml")); !os.IsNotExist(err) {
		t.Fatal("dry-run 不应写文件")
	}
	if len(e.runner.calls) != 0 {
		t.Fatalf("dry-run 不应执行命令: %v", e.runner.calls)
	}
}

func TestApplyFailureRollsBack(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)

	const logical = "/etc/netplan/60-bond-bond0.yaml"
	host := hostPath(e.root, logical)
	const original = "# 用户原有配置\nnetwork:\n  version: 2\n"
	if err := os.MkdirAll(filepath.Dir(host), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(host, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	e.runner.failContains = "netplan apply"
	e.runner.failOnce = true

	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.BuildDiffs(e.paths); err != nil {
		t.Fatal(err)
	}
	if plan.Diffs[0].IsNew {
		t.Fatal("已存在文件不应标记 IsNew")
	}
	if len(plan.Diffs[0].Lines) == 0 {
		t.Fatal("应产生 diff 行")
	}

	res, err := Execute(context.Background(), e.deps(), plan, Options{SkipVerify: true})
	if err == nil {
		t.Fatal("期望生效失败")
	}
	if !res.RolledBack {
		t.Error("应标记已回滚")
	}

	var execErr *ExecError
	if !errors.As(err, &execErr) {
		t.Fatalf("错误类型不符: %T", err)
	}
	if !execErr.RolledBack {
		t.Error("ExecError 应标记已回滚")
	}
	if !strings.Contains(err.Error(), "已自动回滚") {
		t.Errorf("错误信息应说明已回滚: %v", err)
	}

	data, readErr := os.ReadFile(host)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != original {
		t.Fatalf("文件未还原:\n%s", data)
	}

	m, _ := e.store.Load(res.SnapshotID)
	if m.Result != backup.ResultRolledBack {
		t.Errorf("快照结果应为 rolled_back，实际 %q", m.Result)
	}
}

func TestPrecheckFailureRollsBack(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)
	e.runner.failContains = "netplan generate"

	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}
	res, err := Execute(context.Background(), e.deps(), plan, Options{SkipVerify: true})
	if err == nil {
		t.Fatal("期望校验失败")
	}
	if !res.RolledBack {
		t.Error("应标记已回滚")
	}
	if _, statErr := os.Stat(hostPath(e.root, "/etc/netplan/60-bond-bond0.yaml")); !os.IsNotExist(statErr) {
		t.Error("回滚后不应残留新建文件")
	}
	if e.runner.called("netplan apply") {
		t.Error("预校验失败时不应执行生效命令")
	}
}

func TestNoApplyOnlyWrites(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)
	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}

	res, err := Execute(context.Background(), e.deps(), plan, Options{NoApply: true, SkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Error("NoApply 时不应标记已生效")
	}
	if e.runner.called("netplan apply") {
		t.Error("NoApply 时不应执行生效命令")
	}
	if _, statErr := os.Stat(hostPath(e.root, "/etc/netplan/60-bond-bond0.yaml")); statErr != nil {
		t.Error("配置文件应已写入")
	}
}

func TestCentOSDeleteRestoresSlaveFromSnapshot(t *testing.T) {
	root := t.TempDir()
	paths := distro.Paths{Root: root}
	d := distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg}
	store := backup.NewStore(paths.HostBackupDir(), paths.Host, "test")
	r, err := render.New(d, paths)
	if err != nil {
		t.Fatal(err)
	}

	const bondLogical = "/etc/sysconfig/network-scripts/ifcfg-bond0"
	const slaveLogical = "/etc/sysconfig/network-scripts/ifcfg-enp1s0"
	const slaveOriginal = "DEVICE=enp1s0\nBOOTPROTO=dhcp\nONBOOT=yes\n"

	writeFile(t, hostPath(root, bondLogical), "DEVICE=bond0\n")
	writeFile(t, hostPath(root, slaveLogical), slaveOriginal)

	// 先记录一次「配置 Bond 之前」的快照。
	if _, err := store.Create(backup.Meta{Operation: backup.OperationCreate}, []string{slaveLogical}); err != nil {
		t.Fatal(err)
	}

	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	plan, err := NewDeletePlan(d, r, cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	if plan.OriginalsSnapshot == "" {
		t.Error("应命中历史快照")
	}
	if plan.ExpectPresent {
		t.Error("删除操作不应期望 Bond 存在")
	}

	fr := &fakeRunner{}
	deps := Deps{Paths: paths, Runner: fr, Store: store}
	res, err := Execute(context.Background(), deps, plan, Options{SkipVerify: true})
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if !res.Applied {
		t.Error("应标记为已生效")
	}

	if _, err := os.Stat(hostPath(root, bondLogical)); !os.IsNotExist(err) {
		t.Error("Bond 配置应被删除")
	}
	data, err := os.ReadFile(hostPath(root, slaveLogical))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != slaveOriginal {
		t.Errorf("成员口应还原为原始内容，实际:\n%s", data)
	}
	if !fr.called("systemctl restart network") {
		t.Errorf("应执行 CentOS 生效命令，实际 %v", fr.calls)
	}
}

func TestNewCreatePlanRejectsInvalidConfig(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0"} // 少于两个
	if _, err := NewCreatePlan(e.distro, r, cfg); err == nil {
		t.Fatal("非法配置应被拒绝")
	}
}

func TestExecuteRequiresStore(t *testing.T) {
	e := newEnv(t)
	r, _ := render.New(e.distro, e.paths)
	plan, err := NewCreatePlan(e.distro, r, staticConfig())
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{Paths: e.paths, Runner: e.runner}
	if _, err := Execute(context.Background(), deps, plan, Options{}); err == nil {
		t.Fatal("缺少快照仓库时应失败")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// centosDeletePlan 构造 CentOS 7 删除 bond0 的计划与运行环境。
func centosDeletePlan(t *testing.T) (*Plan, env) {
	t.Helper()
	root := t.TempDir()
	paths := distro.Paths{Root: root}
	d := distro.Distro{ID: "centos", VersionID: "7", Backend: distro.BackendIfcfg}
	r, err := render.New(d, paths)
	if err != nil {
		t.Fatal(err)
	}
	store := backup.NewStore(paths.HostBackupDir(), paths.Host, "test")

	cfg := model.DefaultConfig()
	cfg.Name = "bond0"
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	plan, err := NewDeletePlan(d, r, cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{}
	return plan, env{paths: paths, distro: d, store: store, runner: fr, root: root}
}

func TestDeletePlanIncludesDeviceRemoval(t *testing.T) {
	plan, e := centosDeletePlan(t)

	want := [][]string{
		{"ip", "link", "set", "bond0", "down"},
		{"ip", "link", "del", "bond0"},
	}
	if !reflect.DeepEqual(plan.RemoveCmds, want) {
		t.Fatalf("RemoveCmds = %v，期望 %v", plan.RemoveCmds, want)
	}

	// 创建流程不应包含设备清理命令。
	r, err := render.New(e.distro, e.paths)
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultConfig()
	cfg.Slaves = []string{"enp1s0", "enp2s0"}
	create, err := NewCreatePlan(e.distro, r, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(create.RemoveCmds) != 0 {
		t.Errorf("创建计划不应包含清理命令: %v", create.RemoveCmds)
	}
}

func TestDeleteToleratesMissingDevice(t *testing.T) {
	plan, e := centosDeletePlan(t)
	e.runner.failContains = "ip link del"
	e.runner.failStderr = `Cannot find device "bond0"`

	res, err := Execute(context.Background(), e.deps(), plan, Options{SkipVerify: true})
	if err != nil {
		t.Fatalf("设备本来就不存在，不应视为失败: %v", err)
	}
	if !res.Applied {
		t.Error("应标记为已生效")
	}
	if !e.runner.called("ip link set bond0 down") {
		t.Errorf("应先关闭设备: %v", e.runner.calls)
	}
	if !e.runner.called("systemctl restart network") {
		t.Errorf("仍应执行生效命令: %v", e.runner.calls)
	}
}

func TestDeleteAbortsWhenRemoveDeviceDenied(t *testing.T) {
	plan, e := centosDeletePlan(t)
	e.runner.failContains = "ip link del"
	e.runner.failStderr = "RTNETLINK answers: Operation not permitted"

	_, err := Execute(context.Background(), e.deps(), plan, Options{SkipVerify: true})
	if err == nil {
		t.Fatal("权限不足时应中止流程")
	}
	if !strings.Contains(err.Error(), "清理内核 Bond 设备失败") {
		t.Errorf("错误信息应说明清理失败: %v", err)
	}
	if e.runner.called("systemctl restart network") {
		t.Errorf("清理失败时不应继续执行生效命令: %v", e.runner.calls)
	}
}

func TestBondStillPresentErrorIncludesGuidance(t *testing.T) {
	err := bondStillPresentError("bond0")
	for _, want := range []string{"ip link set bond0 down", "ip link del bond0", "max_bonds"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息缺少 %q：%v", want, err)
		}
	}
}
