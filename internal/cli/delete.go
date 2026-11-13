package cli

import (
	"flag"
	"fmt"

	"bond-tool/internal/apply"
	"bond-tool/internal/distro"
	"bond-tool/internal/inspect"
	"bond-tool/internal/model"
)

func runDelete(c Context, args []string) int {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(c.Stderr, "用法: bond-tool delete <bond 名称> [选项]")
		fs.PrintDefaults()
	}
	dryRun := fs.Bool("dry-run", false, "只打印将要执行的操作")
	yes := fs.Bool("yes", false, "跳过二次确认")
	noApply := fs.Bool("no-apply", false, "只删除配置文件，不执行生效命令")

	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return ExitUsage
	}
	name := fs.Arg(0)

	bond, err := inspect.FindBond(c.Paths, name)
	if err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitNotFound
	}

	cfg := model.DefaultConfig()
	cfg.Name = bond.Name
	if mode, parseErr := model.ParseMode(bond.ModeName); parseErr == nil {
		cfg.Mode = mode
	}
	for _, s := range bond.Slaves {
		cfg.Slaves = append(cfg.Slaves, s.Interface)
	}

	if !*dryRun {
		if err := distro.CheckRoot(); err != nil {
			fmt.Fprintf(c.Stderr, "%v\n", err)
			return ExitPermission
		}
	}

	plan, err := apply.NewDeletePlan(c.Distro, c.Renderer, cfg, c.Store)
	if err != nil {
		fmt.Fprintf(c.Stderr, "生成删除计划失败: %v\n", err)
		return ExitInvalidConfig
	}
	if err := plan.BuildDiffs(c.Paths); err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitRuntime
	}

	fmt.Fprintf(c.Stdout, "待删除 Bond: %s（%s），成员口: %v\n\n", bond.Name, bond.ModeName, cfg.Slaves)
	if plan.OriginalsSnapshot != "" {
		fmt.Fprintf(c.Stdout, "成员口配置将从快照 %s 还原\n\n", plan.OriginalsSnapshot)
	} else {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiYellow, "未找到历史快照，成员口将写入中性配置（不配置地址）"))
		fmt.Fprintln(c.Stdout)
	}

	for _, d := range plan.Diffs {
		printDiff(c.Stdout, d)
	}

	if *dryRun {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiYellow, "dry-run：未做任何修改"))
		return ExitOK
	}

	if !*yes && !confirm(c, fmt.Sprintf("即将删除 Bond %s，确认继续？", bond.Name)) {
		fmt.Fprintln(c.Stderr, "已取消")
		return ExitUsage
	}

	return executePlan(c, plan, apply.Options{NoApply: *noApply})
}
