package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"bond-tool/internal/apply"
	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
)

func runBackup(c Context, args []string) int {
	if len(args) == 0 {
		backupUsage(c.Stderr)
		return ExitUsage
	}
	switch args[0] {
	case "list":
		return runBackupList(c, args[1:])
	case "restore":
		return runBackupRestore(c, args[1:])
	case "prune":
		return runBackupPrune(c, args[1:])
	case "-h", "--help", "help":
		backupUsage(c.Stdout)
		return ExitOK
	default:
		backupUsage(c.Stderr)
		return ExitUsage
	}
}

func backupUsage(w io.Writer) {
	fmt.Fprintln(w, `用法:
  bond-tool backup list [--json]
  bond-tool backup restore <快照 ID> [--yes] [--no-apply]
  bond-tool backup prune --keep <数量>`)
}

func runBackupList(c Context, args []string) int {
	fs := flag.NewFlagSet("backup list", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	jsonOut := fs.Bool("json", false, "以 JSON 输出")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	list, err := c.Store.List()
	if err != nil {
		fmt.Fprintf(c.Stderr, "读取快照失败: %v\n", err)
		return ExitRuntime
	}
	if *jsonOut {
		if list == nil {
			list = []backup.Manifest{}
		}
		return printJSON(c.Stdout, list)
	}
	printManifests(c.Stdout, list)
	return ExitOK
}

func runBackupRestore(c Context, args []string) int {
	fs := flag.NewFlagSet("backup restore", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	yes := fs.Bool("yes", false, "跳过二次确认")
	noApply := fs.Bool("no-apply", false, "只还原文件，不执行生效命令")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if fs.NArg() < 1 {
		backupUsage(c.Stderr)
		return ExitUsage
	}
	id := fs.Arg(0)

	m, err := c.Store.Load(id)
	if err != nil {
		fmt.Fprintf(c.Stderr, "找不到快照 %s: %v\n", id, err)
		return ExitNotFound
	}

	if err := distro.CheckRoot(); err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitPermission
	}

	fmt.Fprintf(c.Stdout, "快照 %s（%s，操作 %s，Bond %s）\n",
		m.ID, m.CreatedAt.Format("2006-01-02 15:04:05"), m.Operation, m.BondName)
	var existing, missing []string
	for _, f := range m.Files {
		if f.Existed {
			existing = append(existing, f.Path)
		} else {
			missing = append(missing, f.Path)
		}
	}
	fmt.Fprintf(c.Stdout, "将还原 %d 个文件，删除 %d 个新增文件\n", len(existing), len(missing))
	for _, p := range existing {
		fmt.Fprintf(c.Stdout, "  还原 %s\n", p)
	}
	for _, p := range missing {
		fmt.Fprintf(c.Stdout, "  删除 %s\n", p)
	}
	fmt.Fprintln(c.Stdout)

	if !*yes && !confirm(c, "确认恢复该快照？") {
		fmt.Fprintln(c.Stderr, "已取消")
		return ExitUsage
	}

	// 与 apply / delete 共用同一把文件锁，避免并发修改配置。
	unlock, err := apply.AcquireLock(c.Paths.HostLockFile())
	if err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitRuntime
	}
	defer unlock()

	restored, err := c.Store.Restore(id)
	if err != nil {
		fmt.Fprintf(c.Stderr, "恢复失败（快照 %s，可重新执行本命令重试）: %v\n", id, err)
		return ExitRuntime
	}
	fmt.Fprintf(c.Stdout, "%s 已恢复 %d 个文件\n", paint(c.Stdout, ansiGreen, "✓"), len(restored))

	if *noApply {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiYellow, "已跳过生效命令，请手工执行生效命令"))
		return ExitOK
	}

	for _, cmd := range c.Renderer.ApplyCmds() {
		if len(cmd) == 0 {
			continue
		}
		res, err := c.Runner.Run(context.Background(), 90*time.Second, cmd[0], cmd[1:]...)
		if err != nil {
			fmt.Fprintf(c.Stderr, "重新加载配置失败: %v\n%s\n", err, res.Combined())
			return ExitApplyFailed
		}
	}
	fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiGreen, "✓ 配置已重新加载"))
	return ExitOK
}

func runBackupPrune(c Context, args []string) int {
	fs := flag.NewFlagSet("backup prune", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	keep := fs.Int("keep", 20, "保留最新的快照数量")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if *keep <= 0 {
		fmt.Fprintln(c.Stderr, "--keep 必须大于 0")
		return ExitUsage
	}

	removed, err := c.Store.Prune(*keep)
	if err != nil {
		fmt.Fprintf(c.Stderr, "清理失败: %v\n", err)
		return ExitRuntime
	}
	if len(removed) == 0 {
		fmt.Fprintln(c.Stdout, "没有需要清理的快照")
		return ExitOK
	}
	for _, id := range removed {
		fmt.Fprintf(c.Stdout, "已删除快照 %s\n", id)
	}
	return ExitOK
}
