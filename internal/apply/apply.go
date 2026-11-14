package apply

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/fsutil"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
	"bond-tool/internal/version"
)

// 各阶段超时。
const (
	precheckTimeout = 30 * time.Second
	applyTimeout    = 90 * time.Second
	verifyTimeout   = 10 * time.Second
)

// Options 控制执行行为。
type Options struct {
	// DryRun 只生成计划不落盘。
	DryRun bool
	// NoApply 只写配置，不执行生效命令。
	NoApply bool
	// SkipVerify 跳过生效后的 Bond 接口校验（测试用）。
	SkipVerify bool
}

// Deps 是执行依赖。
type Deps struct {
	Paths    distro.Paths
	Runner   runner.Runner
	Store    *backup.Store
	Logger   *slog.Logger
	LockFile string
}

// Result 是一次执行的结果。
type Result struct {
	SnapshotID string
	DryRun     bool
	Applied    bool
	RolledBack bool
	Duration   time.Duration
	Output     string
}

// ExecError 是执行失败的错误，携带回滚状态。
type ExecError struct {
	Err         error
	RolledBack  bool
	RollbackErr error
	SnapshotID  string
	ManualHint  string
}

func (e *ExecError) Error() string {
	var b strings.Builder
	b.WriteString(e.Err.Error())
	switch {
	case e.RolledBack && e.RollbackErr == nil:
		b.WriteString("\n已自动回滚到变更前的配置")
	case e.RolledBack:
		b.WriteString("\n配置文件已还原，但重新加载旧配置失败，需要人工确认")
	default:
		b.WriteString("\n回滚失败")
		if e.RollbackErr != nil {
			b.WriteString("：" + e.RollbackErr.Error())
		}
		b.WriteString("\n请手工恢复，快照 ID: " + e.SnapshotID)
	}
	if e.ManualHint != "" {
		b.WriteString("\n" + e.ManualHint)
	}
	return b.String()
}

func (e *ExecError) Unwrap() error { return e.Err }

// Execute 执行计划：备份 → 写盘 → 校验 → 生效 → 后置检查，失败自动回滚。
func Execute(ctx context.Context, deps Deps, plan *Plan, opts Options) (res Result, err error) {
	start := time.Now()
	res = Result{}
	defer func() { res.Duration = time.Since(start) }()

	if opts.DryRun {
		res.DryRun = true
		return res, nil
	}

	unlock, err := acquireLock(deps.LockFile)
	if err != nil {
		return res, err
	}
	defer unlock()

	if deps.Store == nil {
		return res, errors.New("缺少快照仓库，拒绝在无备份的情况下修改配置")
	}

	meta := backup.Meta{
		Distro:      plan.Distro.DisplayName(),
		Operation:   plan.Op,
		BondName:    plan.Config.Name,
		Mode:        plan.Config.Mode.String(),
		ToolVersion: version.Version,
	}
	snapshot, err := deps.Store.Create(meta, plan.BackupTargets)
	if err != nil {
		return res, fmt.Errorf("创建配置快照失败: %w", err)
	}
	res.SnapshotID = snapshot.ID
	logf(deps.Logger, slog.LevelInfo, "已创建配置快照", "snapshot", snapshot.ID, "files", len(snapshot.Files))

	if err := writeArtifacts(deps.Paths, plan.Artifacts); err != nil {
		return rollback(deps, plan, res, fmt.Errorf("写入配置文件失败: %w", err), false)
	}
	logf(deps.Logger, slog.LevelInfo, "配置文件已写入", "operation", plan.Op, "bond", plan.Config.Name)

	if out, err := runCommands(ctx, deps, plan.PrecheckCmds, precheckTimeout); err != nil {
		return rollback(deps, plan, res, fmt.Errorf("配置语法校验失败: %w", err), false)
	} else if out != "" {
		res.Output = strings.TrimSpace(res.Output + "\n" + out)
	}

	if opts.NoApply {
		_ = deps.Store.UpdateResult(snapshot.ID, backup.ResultSuccess, res.Output)
		return res, nil
	}

	// 删除操作需要先清理内核设备：systemctl restart network 只按 ifcfg
	// 处理接口，不会移除已由 bonding 驱动创建的 netdevice。
	if len(plan.RemoveCmds) > 0 {
		out, rmErr := runTolerantCommands(ctx, deps, plan.RemoveCmds, precheckTimeout)
		if strings.TrimSpace(out) != "" {
			res.Output = strings.TrimSpace(res.Output + "\n" + out)
		}
		if rmErr != nil {
			return rollback(deps, plan, res, fmt.Errorf("清理内核 Bond 设备失败: %w", rmErr), false)
		}
		logf(deps.Logger, slog.LevelInfo, "已清理内核 Bond 设备", "bond", plan.Config.Name)
	}

	output, err := runCommands(ctx, deps, plan.ApplyCmds, applyTimeout)
	res.Output = strings.TrimSpace(res.Output + "\n" + output)
	if err != nil {
		return rollback(deps, plan, res, fmt.Errorf("使配置生效失败: %w", err), true)
	}

	// 注入 Root 时代表测试/沙箱环境，没有真实的 /proc/net/bonding，跳过校验。
	if !opts.SkipVerify && deps.Paths.Root == "" {
		if err := verifyBond(ctx, deps.Paths, plan.Config.Name, plan.ExpectPresent); err != nil {
			return rollback(deps, plan, res, err, true)
		}
	}

	res.Applied = true
	_ = deps.Store.UpdateResult(snapshot.ID, backup.ResultSuccess, res.Output)
	logf(deps.Logger, slog.LevelInfo, "配置已生效", "bond", plan.Config.Name, "snapshot", snapshot.ID)
	return res, nil
}

// writeArtifacts 原子写入全部产物；Delete 的产物直接移除。
func writeArtifacts(paths distro.Paths, artifacts []render.FileArtifact) error {
	for _, a := range artifacts {
		host := paths.Host(a.Path)
		if a.Delete {
			if err := os.Remove(host); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%s: %w", a.Path, err)
			}
			continue
		}
		if err := fsutil.WriteFileAtomic(host, a.Content, a.Mode); err != nil {
			return fmt.Errorf("%s: %w", a.Path, err)
		}
	}
	return nil
}

// runCommands 顺序执行命令，返回合并输出。
func runCommands(ctx context.Context, deps Deps, cmds [][]string, timeout time.Duration) (string, error) {
	if deps.Runner == nil {
		return "", errors.New("缺少命令执行器")
	}
	var outputs []string
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		res, err := deps.Runner.Run(ctx, timeout, cmd[0], cmd[1:]...)
		if out := res.Combined(); out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}
	return strings.Join(outputs, "\n"), nil
}

// notFoundMarkers 是「设备本来就不存在」的典型错误输出。
var notFoundMarkers = []string{
	"Cannot find device",
	"does not exist",
	"No such device",
}

// runTolerantCommands 执行清理类命令：设备不存在视为成功，其余错误立即返回。
func runTolerantCommands(ctx context.Context, deps Deps, cmds [][]string, timeout time.Duration) (string, error) {
	if deps.Runner == nil {
		return "", errors.New("缺少命令执行器")
	}
	var outputs []string
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		res, err := deps.Runner.Run(ctx, timeout, cmd[0], cmd[1:]...)
		if out := res.Combined(); out != "" {
			outputs = append(outputs, out)
		}
		if err == nil {
			continue
		}
		if isNotFoundError(res.Combined()) {
			// 设备已经不存在，无需再删。
			continue
		}
		return strings.Join(outputs, "\n"), err
	}
	return strings.Join(outputs, "\n"), nil
}

func isNotFoundError(output string) bool {
	for _, marker := range notFoundMarkers {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

// bondStillPresentError 生成删除后设备仍存在的错误，附可操作的排查指引。
func bondStillPresentError(name string) error {
	return fmt.Errorf("配置已删除，但内核中的 Bond 接口 %s 仍然存在。\n"+
		"删除 ifcfg/netplan 配置不会移除已创建的网络设备，请手工清理：\n"+
		"  ip link set %s down && ip link del %s\n"+
		"若删除后设备立刻重新出现，请检查 /etc/modprobe.d/*.conf 中的 "+
		"options bonding max_bonds（大于 0 时模块加载会自动创建 bond0..N-1）", name, name, name)
}

// verifyBond 轮询 /proc/net/bonding，确认接口已按预期出现或消失。
func verifyBond(ctx context.Context, paths distro.Paths, name string, expectPresent bool) error {
	path := filepath.Join(paths.HostProcBonding(), name)
	deadline := time.Now().Add(verifyTimeout)
	for {
		_, err := os.Stat(path)
		present := err == nil
		if present == expectPresent {
			return nil
		}
		if time.Now().After(deadline) {
			if expectPresent {
				return fmt.Errorf("配置已写入，但 Bond 接口 %s 未生效（%s 不存在），请检查 %s", name, path, paths.ProcBonding())
			}
			return bondStillPresentError(name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// AcquireLock 获取配置修改锁，供快照恢复等需要与 apply 互斥的场景复用。
func AcquireLock(path string) (func(), error) { return acquireLock(path) }

// rollback 从快照还原。reapply 为 true 时重新执行生效命令，使旧配置立即恢复。
func rollback(deps Deps, plan *Plan, res Result, cause error, reapply bool) (Result, error) {
	restored, restoreErr := deps.Store.Restore(res.SnapshotID)
	if restoreErr != nil {
		_ = deps.Store.UpdateResult(res.SnapshotID, "rollback_failed", cause.Error())
		logf(deps.Logger, slog.LevelError, "回滚失败", "snapshot", res.SnapshotID, "error", restoreErr)
		return res, &ExecError{
			Err:         cause,
			RolledBack:  false,
			RollbackErr: restoreErr,
			SnapshotID:  res.SnapshotID,
			ManualHint:  fmt.Sprintf("快照目录包含原始文件，可执行 `bond-tool backup restore %s` 手工恢复", res.SnapshotID),
		}
	}

	var reapplyErr error
	if reapply {
		if _, err := runCommands(context.Background(), deps, plan.ApplyCmds, applyTimeout); err != nil {
			reapplyErr = err
		}
	}

	logf(deps.Logger, slog.LevelWarn, "已回滚配置", "snapshot", res.SnapshotID, "restored", len(restored))

	result := backup.ResultRolledBack
	if reapplyErr != nil {
		result = "rolled_back_apply_failed"
	}
	_ = deps.Store.UpdateResult(res.SnapshotID, result, cause.Error())

	res.RolledBack = true
	hint := fmt.Sprintf("已将 %d 个文件还原为变更前内容，快照 ID: %s", len(restored), res.SnapshotID)
	if reapplyErr != nil {
		hint += "\n重新加载旧配置失败，请手工执行 `netplan apply` 或 `systemctl restart network` 后确认"
	}
	return res, &ExecError{
		Err:         cause,
		RolledBack:  true,
		RollbackErr: reapplyErr,
		SnapshotID:  res.SnapshotID,
		ManualHint:  hint,
	}
}

func logf(logger *slog.Logger, level slog.Level, msg string, args ...any) {
	if logger == nil {
		return
	}
	logger.Log(context.Background(), level, msg, args...)
}
