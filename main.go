package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"bond-tool/colors"
	"bond-tool/internal/backup"
	"bond-tool/internal/cli"
	"bond-tool/internal/distro"
	"bond-tool/internal/logx"
	"bond-tool/internal/render"
	"bond-tool/internal/runner"
	"bond-tool/internal/tui"
	"bond-tool/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// version / help 不依赖发行版与 root，任何环境都应可用。
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			cli.PrintUsage(os.Stdout)
			return cli.ExitOK
		case "-v", "--version", "version":
			fmt.Fprintln(os.Stdout, version.Version)
			return cli.ExitOK
		}
	}

	if cli.IsCommand(args) {
		return runCLI(args)
	}
	return runTUI(args)
}

// runCLI 执行非交互子命令。
func runCLI(args []string) int {
	paths := distro.Paths{}

	d, err := distro.Detect("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitUnsupported
	}
	r, err := render.New(d, paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitUnsupported
	}

	logger, closeLog := setupLogger(paths.LogFile(), false)
	defer closeLog()

	ctx := cli.Context{
		Distro:   d,
		Paths:    paths,
		Renderer: r,
		Store:    backup.NewStore(paths.HostBackupDir(), paths.Host, version.Version),
		Runner:   runner.Exec{},
		Logger:   logger,
	}
	return cli.Run(ctx, args)
}

// runTUI 启动交互式界面。
func runTUI(args []string) int {
	paths := distro.Paths{}

	fs := flag.NewFlagSet("bond-tool", flag.ContinueOnError)
	logFile := fs.String("log-file", paths.LogFile(), "日志文件路径")
	debug := fs.Bool("debug", false, "输出调试日志")
	fs.Usage = func() { cli.PrintUsage(os.Stderr) }
	if err := fs.Parse(args); err != nil {
		return cli.ExitUsage
	}

	d, err := distro.Detect("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitUnsupported
	}

	if err := distro.CheckRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitPermission
	}

	r, err := render.New(d, paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitUnsupported
	}

	logger, closeLog := setupLogger(*logFile, *debug)
	defer closeLog()

	deps := tui.Deps{
		Distro:      d,
		Paths:       paths,
		Renderer:    r,
		Store:       backup.NewStore(paths.HostBackupDir(), paths.Host, version.Version),
		Runner:      runner.Exec{},
		Logger:      logger,
		KeepBackups: 20,
	}

	if _, err := tea.NewProgram(tui.New(deps), tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.ErrorStyle.Render("错误: "+err.Error()))
		return cli.ExitRuntime
	}
	return cli.ExitOK
}

// setupLogger 初始化文件日志；失败时返回 nil logger 并给出提示。
func setupLogger(path string, debug bool) (*slog.Logger, func()) {
	closeFn, err := logx.Setup(path, debug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", colors.WarningStyle.Render("警告: 无法初始化日志文件: "+err.Error()))
		return nil, func() {}
	}
	return slog.Default(), func() { _ = closeFn() }
}
