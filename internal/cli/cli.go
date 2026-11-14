// Package cli 实现非交互子命令，便于脚本与自动化调用。
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
	"bond-tool/internal/version"
)

// 退出码约定。
const (
	ExitOK             = 0
	ExitUsage          = 1
	ExitUnsupported    = 2
	ExitPermission     = 3
	ExitApplyFailed    = 4
	ExitInvalidConfig  = 5
	ExitRollbackFailed = 6
	ExitNotFound       = 7
)

// Context 是子命令共用的运行依赖。
type Context struct {
	Distro   distro.Distro
	Paths    distro.Paths
	Renderer render.Renderer
	Store    *backup.Store
	Runner   runner.Runner
	Logger   *slog.Logger
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
}

// parseFlags 统一处理 flag 解析，保证 -h/--help 返回 0。
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, ExitOK
		}
		return false, ExitUsage
	}
	return true, ExitOK
}

// Commands 是支持的非交互子命令。
var Commands = []string{"apply", "status", "delete", "doctor", "backup", "version", "help"}

// IsCommand 判断参数是否为已知子命令。
func IsCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, c := range Commands {
		if args[0] == c {
			return true
		}
	}
	return false
}

// Run 执行子命令并返回退出码。
func Run(c Context, args []string) int {
	c = withDefaults(c)
	if len(args) == 0 {
		PrintUsage(c.Stdout)
		return ExitUsage
	}

	switch args[0] {
	case "apply":
		return runApply(c, args[1:])
	case "status":
		return runStatus(c, args[1:])
	case "delete":
		return runDelete(c, args[1:])
	case "doctor":
		return runDoctor(c, args[1:])
	case "backup":
		return runBackup(c, args[1:])
	case "version":
		fmt.Fprintln(c.Stdout, version.Version)
		return ExitOK
	case "help", "-h", "--help":
		PrintUsage(c.Stdout)
		return ExitOK
	default:
		fmt.Fprintf(c.Stderr, "未知子命令: %s\n\n", args[0])
		PrintUsage(c.Stderr)
		return ExitUsage
	}
}

// reorderArgs 把布尔/取值 flag 提到位置参数之前，
// 使 `delete bond0 --dry-run` 与 `delete --dry-run bond0` 都能正确解析。
func reorderArgs(fs *flag.FlagSet, args []string) []string {
	bools := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			bools[f.Name] = true
		}
	})

	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") || bools[name] {
				continue
			}
			if i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		positional = append(positional, a)
	}
	return append(flags, positional...)
}

func withDefaults(c Context) Context {
	if c.Stdin == nil {
		c.Stdin = os.Stdin
	}
	if c.Stdout == nil {
		c.Stdout = os.Stdout
	}
	if c.Stderr == nil {
		c.Stderr = os.Stderr
	}
	return c
}

// PrintUsage 打印用法。
func PrintUsage(w io.Writer) {
	fmt.Fprint(w, `bond-tool —— Linux Bond 配置与巡检工具

用法:
  bond-tool                                   进入交互式界面
  bond-tool <子命令> [参数...]

子命令:
  apply     创建或修改 Bond
  status    查看 Bond 状态
  delete    删除 Bond 并还原成员口
  doctor    系统诊断
  backup    快照管理（list / restore / prune）
  version   打印版本
  help      打印本帮助

常用示例:
  bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 802.3ad --yes
  bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 1 \
      --ip 192.168.1.10/24 --gateway 192.168.1.1 --dns 8.8.8.8 --dry-run
  bond-tool status --json
  bond-tool delete bond0 --yes
  bond-tool doctor
  bond-tool backup list
  bond-tool backup restore 20261113-101500 --yes

退出码:
  0 成功            1 参数错误        2 系统不支持
  3 未以 root 运行   4 生效失败已回滚   5 配置校验失败
  6 回滚失败/需人工  7 目标不存在      8 运行时错误

安全提示:
  CentOS 7 执行 systemctl restart network 会造成 SSH 断开，
  建议在 tmux/screen 中操作，或先用 --no-apply 只写配置。
`)
}
