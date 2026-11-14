package cli

import (
	"context"
	"flag"
	"fmt"

	"bond-tool/internal/inspect"
)

func runDoctor(c Context, args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	jsonOut := fs.Bool("json", false, "以 JSON 输出")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	doctor := &inspect.Doctor{Paths: c.Paths, Distro: c.Distro, Runner: c.Runner}
	checks := doctor.Run(context.Background())

	if *jsonOut {
		type item struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Status   string `json:"status"`
			Message  string `json:"message"`
			Advice   string `json:"advice,omitempty"`
			Duration string `json:"duration"`
		}
		out := make([]item, 0, len(checks))
		for _, ch := range checks {
			out = append(out, item{
				ID:       ch.ID,
				Title:    ch.Title,
				Status:   statusName(ch.Status),
				Message:  ch.Message,
				Advice:   ch.Advice,
				Duration: ch.Duration.String(),
			})
		}
		if code := printJSON(c.Stdout, out); code != ExitOK {
			return code
		}
		if inspect.HasFailure(checks) {
			return ExitInvalidConfig
		}
		return ExitOK
	}

	fmt.Fprintln(c.Stdout, "系统诊断")
	fmt.Fprintln(c.Stdout)
	for _, ch := range checks {
		statusLine(c.Stdout, ch)
	}
	if inspect.HasFailure(checks) {
		fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiRed, "存在必须修复的问题"))
		return ExitInvalidConfig
	}
	fmt.Fprintln(c.Stdout, paint(c.Stdout, ansiGreen, "全部关键检查通过"))
	return ExitOK
}

func statusName(s inspect.Status) string {
	switch s {
	case inspect.StatusPass:
		return "pass"
	case inspect.StatusWarn:
		return "warn"
	case inspect.StatusFail:
		return "fail"
	default:
		return "skip"
	}
}
