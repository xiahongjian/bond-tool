package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
)

type fakeRunner struct {
	calls []string
}

func (f *fakeRunner) Run(_ context.Context, _ time.Duration, name string, args ...string) (runner.Result, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return runner.Result{Command: name, Args: args, Stdout: "ok"}, nil
}

type testEnv struct {
	ctx    Context
	runner *fakeRunner
	root   string
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"etc/netplan", "proc/net/bonding", "sys/class/net"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "sys", "class", "net", "bonding_masters"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := distro.Paths{Root: root}
	d := distro.Distro{ID: "ubuntu", VersionID: "22.04", Backend: distro.BackendNetplan}
	r, err := render.New(d, paths)
	if err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{}
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	return &testEnv{
		root:   root,
		runner: fr,
		stdout: stdout,
		stderr: stderr,
		ctx: Context{
			Distro:   d,
			Paths:    paths,
			Renderer: r,
			Store:    backup.NewStore(paths.HostBackupDir(), paths.Host, "test"),
			Runner:   fr,
			Stdin:    strings.NewReader(""),
			Stdout:   stdout,
			Stderr:   stderr,
		},
	}
}

func (e *testEnv) host(logical string) string {
	return filepath.Join(e.root, filepath.FromSlash(strings.TrimPrefix(logical, "/")))
}

func TestRunUnknownCommand(t *testing.T) {
	e := newTestEnv(t)
	if code := Run(e.ctx, []string{"nope"}); code != ExitUsage {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "未知子命令") {
		t.Fatalf("stderr = %q", e.stderr.String())
	}
}

func TestRunVersion(t *testing.T) {
	e := newTestEnv(t)
	if code := Run(e.ctx, []string{"version"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(e.stdout.String()) == "" {
		t.Fatal("应输出版本号")
	}
}

func TestIsCommand(t *testing.T) {
	if !IsCommand([]string{"apply"}) {
		t.Error("apply 应被识别")
	}
	if IsCommand([]string{"--help"}) {
		t.Error("--help 不是子命令")
	}
	if IsCommand(nil) {
		t.Error("空参数不是子命令")
	}
}

func TestApplyDryRun(t *testing.T) {
	e := newTestEnv(t)
	code := runApply(e.ctx, []string{
		"--name", "bond0",
		"--slaves", "enp1s0,enp2s0",
		"--mode", "802.3ad",
		"--ip", "192.168.1.10/24",
		"--gateway", "192.168.1.1",
		"--dns", "8.8.8.8,1.1.1.1",
		"--dry-run",
	})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, e.stderr.String())
	}
	out := e.stdout.String()
	if !strings.Contains(out, "/etc/netplan/60-bond-bond0.yaml") {
		t.Errorf("应展示目标文件:\n%s", out)
	}
	if !strings.Contains(out, "mode: 802.3ad") {
		t.Errorf("应展示生成的 netplan 内容:\n%s", out)
	}
	if !strings.Contains(out, "dry-run") {
		t.Errorf("应提示 dry-run:\n%s", out)
	}
	if _, err := os.Stat(e.host("/etc/netplan/60-bond-bond0.yaml")); !os.IsNotExist(err) {
		t.Fatal("dry-run 不应写文件")
	}
	if len(e.runner.calls) != 0 {
		t.Fatalf("dry-run 不应执行命令: %v", e.runner.calls)
	}
}

func TestApplyRejectsSingleSlave(t *testing.T) {
	e := newTestEnv(t)
	code := runApply(e.ctx, []string{"--slaves", "enp1s0", "--dry-run"})
	if code != ExitInvalidConfig {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "至少需要选择两个物理网口") {
		t.Fatalf("stderr = %q", e.stderr.String())
	}
}

func TestApplyRejectsBadIP(t *testing.T) {
	e := newTestEnv(t)
	code := runApply(e.ctx, []string{"--slaves", "enp1s0,enp2s0", "--ip", "192.168.1.10", "--dry-run"})
	if code != ExitUsage {
		t.Fatalf("exit = %d，参数错误应返回 ExitUsage", code)
	}
}

func TestApplyRejectsCrossSubnetGateway(t *testing.T) {
	e := newTestEnv(t)
	code := runApply(e.ctx, []string{
		"--slaves", "enp1s0,enp2s0", "--ip", "192.168.1.10/24", "--gateway", "10.0.0.1", "--dry-run",
	})
	if code != ExitInvalidConfig {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "不在同一网段") {
		t.Fatalf("stderr = %q", e.stderr.String())
	}
}

func TestApplyRejectsInvalidMode(t *testing.T) {
	e := newTestEnv(t)
	code := runApply(e.ctx, []string{"--slaves", "enp1s0,enp2s0", "--mode", "9", "--dry-run"})
	if code != ExitUsage {
		t.Fatalf("exit = %d，非法模式应返回 ExitUsage", code)
	}
}

const bondSample = `Ethernet Channel Bonding Driver: v3.7.1

Bonding Mode: fault-tolerance (active-backup)
MII Status: up
MII Polling Interval (ms): 100
Up Delay (ms): 0
Down Delay (ms): 0

Slave Interface: enp1s0
MII Status: up
Speed: 1000 Mbps
Duplex: full
Link Failure Count: 0
Aggregator ID: 1
`

func TestStatusTable(t *testing.T) {
	e := newTestEnv(t)
	if err := os.WriteFile(e.host("/proc/net/bonding/bond0"), []byte(bondSample), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runStatus(e.ctx, nil); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	out := e.stdout.String()
	if !strings.Contains(out, "bond0") || !strings.Contains(out, "active-backup") {
		t.Fatalf("输出不符:\n%s", out)
	}
}

func TestStatusJSON(t *testing.T) {
	e := newTestEnv(t)
	if err := os.WriteFile(e.host("/proc/net/bonding/bond0"), []byte(bondSample), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runStatus(e.ctx, []string{"--json"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var items []bondJSON
	if err := json.Unmarshal(e.stdout.Bytes(), &items); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, e.stdout.String())
	}
	if len(items) != 1 || items[0].Name != "bond0" || items[0].Mode != "active-backup" {
		t.Fatalf("JSON 内容不符: %+v", items)
	}
}

func TestStatusNoBond(t *testing.T) {
	e := newTestEnv(t)
	if code := runStatus(e.ctx, nil); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stdout.String(), "当前没有 Bond 接口") {
		t.Fatalf("输出不符: %q", e.stdout.String())
	}
}

func TestDeleteNotFound(t *testing.T) {
	e := newTestEnv(t)
	if code := runDelete(e.ctx, []string{"bond9"}); code != ExitNotFound {
		t.Fatalf("exit = %d", code)
	}
}

func TestDeleteDryRun(t *testing.T) {
	e := newTestEnv(t)
	if err := os.WriteFile(e.host("/proc/net/bonding/bond0"), []byte(bondSample), 0o644); err != nil {
		t.Fatal(err)
	}
	bondFile := e.host("/etc/netplan/60-bond-bond0.yaml")
	if err := os.WriteFile(bondFile, []byte("network: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code := runDelete(e.ctx, []string{"bond0", "--dry-run"}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, e.stderr.String())
	}
	if !strings.Contains(e.stdout.String(), "60-bond-bond0.yaml") {
		t.Fatalf("输出不符:\n%s", e.stdout.String())
	}
	if _, err := os.Stat(bondFile); err != nil {
		t.Fatal("dry-run 不应删除文件")
	}
}

func TestDoctorJSON(t *testing.T) {
	e := newTestEnv(t)
	code := runDoctor(e.ctx, []string{"--json"})
	if code != ExitOK && code != ExitInvalidConfig {
		t.Fatalf("exit = %d", code)
	}
	var items []map[string]any
	if err := json.Unmarshal(e.stdout.Bytes(), &items); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, e.stdout.String())
	}
	if len(items) == 0 {
		t.Fatal("应输出检查项")
	}
}

func TestBackupListEmpty(t *testing.T) {
	e := newTestEnv(t)
	if code := runBackup(e.ctx, []string{"list"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stdout.String(), "暂无快照") {
		t.Fatalf("输出不符: %q", e.stdout.String())
	}
}

func TestBackupListJSON(t *testing.T) {
	e := newTestEnv(t)
	if code := runBackup(e.ctx, []string{"list", "--json"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(e.stdout.String()) != "[]" {
		t.Fatalf("空列表应输出 []，实际 %q", e.stdout.String())
	}
}

func TestBackupPrune(t *testing.T) {
	e := newTestEnv(t)
	if _, err := e.ctx.Store.Create(backup.Meta{Operation: backup.OperationCreate}, []string{"/etc/netplan/x.yaml"}); err != nil {
		t.Fatal(err)
	}
	if code := runBackup(e.ctx, []string{"prune", "--keep", "5"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(e.stdout.String(), "没有需要清理") {
		t.Fatalf("输出不符: %q", e.stdout.String())
	}
}

func TestBackupRestoreNotFound(t *testing.T) {
	e := newTestEnv(t)
	if code := runBackup(e.ctx, []string{"restore", "20260101-000000"}); code != ExitNotFound {
		t.Fatalf("exit = %d", code)
	}
}

func TestSubcommandHelpExitZero(t *testing.T) {
	cases := map[string]func(Context, []string) int{
		"apply":  runApply,
		"status": runStatus,
		"delete": runDelete,
		"doctor": runDoctor,
		"backup": runBackup,
	}
	for name, fn := range cases {
		e := newTestEnv(t)
		if code := fn(e.ctx, []string{"--help"}); code != ExitOK {
			t.Errorf("%s --help 应返回 0，实际 %d", name, code)
		}
	}
}

func TestDoctorJSONFailureExitCode(t *testing.T) {
	e := newTestEnv(t)
	// 删除 netplan 目录，令服务检查失败。
	if err := os.RemoveAll(filepath.Join(e.root, "etc", "netplan")); err != nil {
		t.Fatal(err)
	}
	if code := runDoctor(e.ctx, []string{"--json"}); code != ExitInvalidConfig {
		t.Fatalf("存在失败项时 --json 也应返回 %d，实际 %d", ExitInvalidConfig, code)
	}
}

func TestPrintUsage(t *testing.T) {
	buf := &bytes.Buffer{}
	PrintUsage(buf)
	for _, want := range []string{"apply", "status", "delete", "doctor", "backup", "退出码"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("用法缺少 %q", want)
		}
	}
}
