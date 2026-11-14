// Package runner 统一封装外部命令执行：超时、输出捕获、错误包装。
package runner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// 输出截断上限，避免异常命令刷爆内存与日志。
const maxOutputBytes = 8 * 1024

// Result 是一次命令执行的结果。
type Result struct {
	Command  string
	Args     []string
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
	TimedOut bool
}

// Combined 返回合并后的输出，便于展示。
func (r Result) Combined() string {
	switch {
	case r.Stdout == "" && r.Stderr == "":
		return ""
	case r.Stdout == "":
		return strings.TrimSpace(r.Stderr)
	case r.Stderr == "":
		return strings.TrimSpace(r.Stdout)
	default:
		return strings.TrimSpace(r.Stdout) + "\n" + strings.TrimSpace(r.Stderr)
	}
}

// CommandLine 返回完整命令行文本。
func (r Result) CommandLine() string {
	return strings.TrimSpace(r.Command + " " + strings.Join(r.Args, " "))
}

// Runner 抽象命令执行，便于测试注入。
type Runner interface {
	Run(ctx context.Context, timeout time.Duration, name string, args ...string) (Result, error)
}

// Error 表示命令以非零退出码结束或无法执行。
type Error struct {
	Result Result
	Err    error
}

func (e *Error) Error() string {
	msg := e.Result.CommandLine()
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	} else {
		msg += fmt.Sprintf(": 退出码 %d", e.Result.ExitCode)
	}
	if out := e.Result.Combined(); out != "" {
		msg += "\n" + out
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// IsError 判断错误链中是否包含命令执行错误。
func IsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Exec 是真实的命令执行器。
type Exec struct{}

// Run 执行命令。timeout <= 0 时默认 30 秒。
func (Exec) Run(ctx context.Context, timeout time.Duration, name string, args ...string) (Result, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	res := Result{Command: name, Args: args}
	cmd := exec.CommandContext(runCtx, name, args...)
	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	err := cmd.Run()
	res.Duration = time.Since(start)
	res.Stdout = stdout.String()
	res.Stderr = stderr.String()

	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
		return res, &Error{Result: res, Err: fmt.Errorf("执行超时（%s）", timeout)}
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, &Error{Result: res}
	}
	if err != nil {
		return res, &Error{Result: res, Err: err}
	}
	return res, nil
}

// limitedBuffer 是带截断的缓冲区。
type limitedBuffer struct {
	buf strings.Builder
	// overflow 标记已发生截断。
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() >= maxOutputBytes {
		b.overflow = true
		return len(p), nil
	}
	room := maxOutputBytes - b.buf.Len()
	if len(p) > room {
		b.buf.Write(p[:room])
		b.overflow = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string {
	s := b.buf.String()
	if b.overflow {
		s += "\n...（输出已截断）"
	}
	return s
}
