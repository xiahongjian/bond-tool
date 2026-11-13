package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"strings"

	"bond-tool/internal/apply"
	"bond-tool/internal/distro"
	"bond-tool/internal/inspect"
	"bond-tool/internal/model"
	"bond-tool/internal/validate"
)

// ExitRuntime 表示运行时错误（读取系统信息失败等）。
const ExitRuntime = 8

func runApply(c Context, args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(c.Stderr, "用法: bond-tool apply --slaves enp1s0,enp2s0 [选项]")
		fs.PrintDefaults()
	}

	name := fs.String("name", "bond0", "Bond 名称")
	slaves := fs.String("slaves", "", "成员网口，逗号分隔，至少两个")
	mode := fs.String("mode", string(model.ModeActiveBackup), "Bond 模式：编号 0-6 或名称（如 802.3ad）")
	miimon := fs.Int("miimon", 100, "链路检测间隔（毫秒），0 表示关闭")
	lacpRate := fs.String("lacp-rate", "", "LACP 速率 slow/fast，仅 802.3ad")
	hashPolicy := fs.String("hash-policy", "", "哈希策略，仅 802.3ad / balance-xor")
	primary := fs.String("primary", "", "主网口，仅 active-backup")
	upDelay := fs.Int("up-delay", 0, "上线延迟（毫秒）")
	downDelay := fs.Int("down-delay", 0, "下线延迟（毫秒）")
	ipFlag := fs.String("ip", "", "静态地址，带前缀长度，如 192.168.1.10/24")
	gateway := fs.String("gateway", "", "网关地址")
	dns := fs.String("dns", "", "DNS 服务器，逗号分隔，最多三个")
	dryRun := fs.Bool("dry-run", false, "只打印将要写入的内容，不做任何修改")
	yes := fs.Bool("yes", false, "跳过二次确认")
	noApply := fs.Bool("no-apply", false, "只写入配置文件，不执行生效命令")

	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	modeValue, err := model.ParseMode(*mode)
	if err != nil {
		fmt.Fprintf(c.Stderr, "参数错误: %v\n", err)
		return ExitUsage
	}

	cfg := model.DefaultConfig()
	cfg.Name = *name
	cfg.Slaves = splitCSV(*slaves)
	cfg.Mode = modeValue
	cfg.MIIMonitor = *miimon
	cfg.UpDelay = *upDelay
	cfg.DownDelay = *downDelay
	cfg.LACPRate = strings.TrimSpace(*lacpRate)
	cfg.HashPolicy = strings.TrimSpace(*hashPolicy)
	cfg.Primary = strings.TrimSpace(*primary)
	cfg.DHCP = strings.TrimSpace(*ipFlag) == ""

	if !cfg.DHCP {
		ip, network, err := net.ParseCIDR(strings.TrimSpace(*ipFlag))
		if err != nil {
			fmt.Fprintf(c.Stderr, "参数错误: --ip 需要 CIDR 格式，如 192.168.1.10/24\n")
			return ExitUsage
		}
		prefix, _ := network.Mask.Size()
		cfg.Address = ip.String()
		cfg.PrefixLength = prefix
		cfg.Gateway = strings.TrimSpace(*gateway)
		cfg.DNSServers = splitCSV(*dns)
	}

	cfg = cfg.WithModeDefaults()
	if err := validate.Config(cfg); err != nil {
		fmt.Fprintf(c.Stderr, "配置校验失败: %v\n", err)
		return ExitInvalidConfig
	}

	if !*dryRun {
		if err := distro.CheckRoot(); err != nil {
			fmt.Fprintf(c.Stderr, "%v\n", err)
			return ExitPermission
		}
	}

	plan, err := apply.NewCreatePlan(c.Distro, c.Renderer, cfg)
	if err != nil {
		fmt.Fprintf(c.Stderr, "生成配置失败: %v\n", err)
		return ExitInvalidConfig
	}
	if err := plan.BuildDiffs(c.Paths); err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitRuntime
	}

	for _, d := range plan.Diffs {
		printDiff(c.Stdout, d)
	}

	if !plan.HasChanges() && !*dryRun {
		fmt.Fprintln(c.Stdout, "目标配置与现有配置一致，无需变更")
		return ExitOK
	}

	if *dryRun {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiYellow, "dry-run：以上内容未写入任何文件"))
		return ExitOK
	}

	// 静态地址时顺带做一次免费 ARP 冲突探测（未安装 arping 时自动跳过）。
	if !cfg.DHCP && len(cfg.Slaves) > 0 {
		check := inspect.IPConflictCheck(context.Background(), c.Runner, cfg.Slaves[0], cfg.Address)
		if check.Status == inspect.StatusWarn {
			fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiYellow, "警告: "+check.Message))
			fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiGray, "      "+check.Advice))
			fmt.Fprintln(c.Stdout)
		}
	}

	if !*yes && !confirm(c, fmt.Sprintf("即将写入 %d 个文件并执行生效命令，确认继续？", len(plan.Artifacts))) {
		fmt.Fprintln(c.Stderr, "已取消")
		return ExitUsage
	}

	return executePlan(c, plan, apply.Options{NoApply: *noApply})
}

// executePlan 执行计划并输出结果。
func executePlan(c Context, plan *apply.Plan, opts apply.Options) int {
	res, err := apply.Execute(context.Background(), applyDeps(c), plan, opts)
	if err != nil {
		fmt.Fprintln(c.Stderr, paint(c.Stderr, ansiRed, "错误: "+err.Error()))
		var execErr *apply.ExecError
		if errors.As(err, &execErr) {
			// 完全回滚且旧配置已重新加载才算“已回滚”；
			// 回滚后无法重新加载旧配置时仍需人工介入。
			if !execErr.RolledBack || execErr.RollbackErr != nil {
				return ExitRollbackFailed
			}
			return ExitApplyFailed
		}
		return ExitRuntime
	}

	switch {
	case res.Applied:
		fmt.Fprintf(c.Stdout, "%s 配置已生效（耗时 %s，快照 %s）\n",
			paint(c.Stdout, ansiGreen, "✓"), res.Duration.Round(1e6), res.SnapshotID)
	case opts.NoApply:
		fmt.Fprintf(c.Stdout, "%s 配置已写入但未生效（快照 %s），请手工执行生效命令\n",
			paint(c.Stdout, ansiYellow, "!"), res.SnapshotID)
	default:
		fmt.Fprintf(c.Stdout, "完成（快照 %s）\n", res.SnapshotID)
	}
	if res.Output != "" {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiGray, res.Output))
	}
	return ExitOK
}

func confirm(c Context, prompt string) bool {
	fmt.Fprintf(c.Stdout, "%s 输入 yes 继续: ", prompt)
	reader := bufio.NewReader(c.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(line), "yes")
}

func splitCSV(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func applyDeps(c Context) apply.Deps {
	return apply.Deps{
		Paths:    c.Paths,
		Runner:   c.Runner,
		Store:    c.Store,
		Logger:   c.Logger,
		LockFile: c.Paths.HostLockFile(),
	}
}
