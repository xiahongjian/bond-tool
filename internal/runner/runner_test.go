package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain 让本测试二进制可被当作辅助进程使用。
func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		switch os.Getenv("HELPER_ACTION") {
		case "echo":
			fmt.Print("hello")
			os.Exit(0)
		case "fail":
			fmt.Fprint(os.Stderr, "boom")
			os.Exit(3)
		case "sleep":
			time.Sleep(3 * time.Second)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func helperArgs(action string) (string, []string) {
	return os.Args[0], []string{"-test.run=TestHelperProcess"}
}

func prepareHelper(t *testing.T, action string) {
	t.Helper()
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	t.Setenv("HELPER_ACTION", action)
}

func TestHelperProcess(t *testing.T) {
	// 仅作为辅助进程入口，正常测试时直接跳过。
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		t.Skip("辅助进程")
	}
}

func TestExecSuccess(t *testing.T) {
	prepareHelper(t, "echo")
	name, args := helperArgs("echo")

	res, err := Exec{}.Run(context.Background(), 10*time.Second, name, args...)
	if err != nil {
		t.Fatalf("非预期错误: %v", err)
	}
	if res.Stdout != "hello" {
		t.Fatalf("stdout = %q", res.Stdout)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d", res.ExitCode)
	}
	if res.Duration <= 0 {
		t.Fatal("应记录耗时")
	}
	if got := res.CommandLine(); !strings.Contains(got, name) {
		t.Fatalf("CommandLine = %q", got)
	}
}

func TestExecNonZeroExit(t *testing.T) {
	prepareHelper(t, "fail")
	name, args := helperArgs("fail")

	res, err := Exec{}.Run(context.Background(), 10*time.Second, name, args...)
	if err == nil {
		t.Fatal("期望返回错误")
	}
	if res.ExitCode != 3 {
		t.Fatalf("exit = %d, want 3", res.ExitCode)
	}
	e, ok := IsError(err)
	if !ok {
		t.Fatalf("错误类型不符: %T", err)
	}
	if e.Result.Stderr == "" {
		t.Fatal("应捕获 stderr")
	}
	if !strings.Contains(err.Error(), "退出码 3") {
		t.Fatalf("错误信息应包含退出码，实际 %q", err.Error())
	}
}

func TestExecTimeout(t *testing.T) {
	prepareHelper(t, "sleep")
	name, args := helperArgs("sleep")

	res, err := Exec{}.Run(context.Background(), 300*time.Millisecond, name, args...)
	if err == nil {
		t.Fatal("期望超时错误")
	}
	if !res.TimedOut {
		t.Fatal("应标记超时")
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Fatalf("错误信息应说明超时: %v", err)
	}
}

func TestExecMissingCommand(t *testing.T) {
	_, err := Exec{}.Run(context.Background(), time.Second, "definitely-not-exists-xyz")
	if err == nil {
		t.Fatal("期望错误")
	}
	if _, ok := IsError(err); !ok {
		t.Fatalf("错误类型不符: %T", err)
	}
}

func TestResultCombined(t *testing.T) {
	r := Result{Stdout: "out", Stderr: "err"}
	if got := r.Combined(); got != "out\nerr" {
		t.Fatalf("Combined = %q", got)
	}
	if got := (Result{Stdout: "only"}).Combined(); got != "only" {
		t.Fatalf("Combined = %q", got)
	}
	if got := (Result{}).Combined(); got != "" {
		t.Fatalf("Combined = %q", got)
	}
}

func TestErrorUnwrap(t *testing.T) {
	base := errors.New("base")
	e := &Error{Result: Result{Command: "x"}, Err: base}
	if !errors.Is(e, base) {
		t.Fatal("Unwrap 应返回原始错误")
	}
	if !strings.Contains(e.Error(), "x") {
		t.Fatalf("错误信息应包含命令名: %s", e.Error())
	}
}
