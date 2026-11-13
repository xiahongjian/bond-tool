package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"bond-tool/internal/apply"
	"bond-tool/internal/backup"
	"bond-tool/internal/inspect"
)

// 颜色控制。
const (
	ansiRed    = "31"
	ansiGreen  = "32"
	ansiYellow = "33"
	ansiGray   = "90"
	ansiBold   = "1"
)

var colorDisabled = false

// SetNoColor 关闭彩色输出。
func SetNoColor(v bool) { colorDisabled = v }

func colorEnabled(w io.Writer) bool {
	if colorDisabled {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func paint(w io.Writer, code, s string) string {
	if !colorEnabled(w) {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// printDiff 以纯文本方式展示文件差异。
func printDiff(w io.Writer, d apply.Diff) {
	header := d.Path
	switch {
	case d.Delete:
		header += "  （删除）"
	case d.IsNew:
		header += fmt.Sprintf("  （新建，%o）", d.Mode)
	default:
		header += fmt.Sprintf("  （修改，%o）", d.Mode)
	}
	fmt.Fprintln(w, paint(w, ansiBold, "=== "+header))

	switch {
	case d.TooLarge:
		fmt.Fprintln(w, paint(w, ansiGray, "    内容较大，已跳过逐行对比"))
	case d.Binary:
		fmt.Fprintln(w, paint(w, ansiGray, "    二进制内容，已跳过逐行对比"))
	case len(d.Lines) == 0:
		fmt.Fprintln(w, paint(w, ansiGray, "    无变化"))
	default:
		added, removed := d.Stats()
		fmt.Fprintln(w, paint(w, ansiGray, fmt.Sprintf("    +%d  -%d", added, removed)))
		for _, l := range d.Lines {
			switch l.Kind {
			case apply.LineAdd:
				fmt.Fprintln(w, paint(w, ansiGreen, "+ "+l.Text))
			case apply.LineDel:
				fmt.Fprintln(w, paint(w, ansiRed, "- "+l.Text))
			default:
				fmt.Fprintln(w, paint(w, ansiGray, "  "+l.Text))
			}
		}
	}
	fmt.Fprintln(w)
}

// printBonds 打印 Bond 列表。
func printBonds(w io.Writer, bonds []inspect.Bond) {
	if len(bonds) == 0 {
		fmt.Fprintln(w, "当前没有 Bond 接口")
		return
	}
	fmt.Fprintf(w, "%-12s %-14s %-6s %-8s %s\n", "名称", "模式", "状态", "成员口", "速率")
	for _, b := range bonds {
		speed := "-"
		for _, s := range b.Slaves {
			if s.Up() && s.Speed != "" {
				speed = s.Speed
				break
			}
		}
		status := b.MIIStatus
		if !b.Up() {
			status = paint(w, ansiRed, "down")
		}
		fmt.Fprintf(w, "%-12s %-14s %-6s %-8s %s\n",
			b.Name, b.ModeName, status,
			fmt.Sprintf("%d/%d 正常", b.HealthySlaves(), len(b.Slaves)), speed)
	}
}

// printManifests 打印快照列表。
func printManifests(w io.Writer, list []backup.Manifest) {
	if len(list) == 0 {
		fmt.Fprintln(w, "暂无快照")
		return
	}
	fmt.Fprintf(w, "%-18s %-8s %-10s %-12s %-6s %s\n", "ID", "操作", "Bond", "模式", "文件", "结果")
	for _, m := range list {
		fmt.Fprintf(w, "%-18s %-8s %-10s %-12s %-6d %s\n",
			m.ID, m.Operation, m.BondName, m.Mode, len(m.Files), m.Result)
	}
}

// printJSON 输出 JSON。
func printJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(w, "输出 JSON 失败: %v\n", err)
		return ExitUsage
	}
	return ExitOK
}

// statusLine 打印诊断结果行。
func statusLine(w io.Writer, c inspect.Check) {
	var marker string
	switch c.Status {
	case inspect.StatusPass:
		marker = paint(w, ansiGreen, "[✓]")
	case inspect.StatusWarn:
		marker = paint(w, ansiYellow, "[!!]")
	case inspect.StatusFail:
		marker = paint(w, ansiRed, "[×]")
	default:
		marker = paint(w, ansiGray, "[-]")
	}
	fmt.Fprintf(w, "%s %s\n", marker, c.Title)
	if c.Message != "" {
		for _, line := range strings.Split(c.Message, "\n") {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
	if c.Advice != "" && c.Status != inspect.StatusPass {
		fmt.Fprintf(w, "    %s %s\n", paint(w, ansiYellow, "建议:"), c.Advice)
	}
	fmt.Fprintln(w)
}
