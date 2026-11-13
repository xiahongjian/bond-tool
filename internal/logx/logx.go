// Package logx 初始化结构化日志，写入文件而非终端，避免破坏 TUI。
package logx

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Setup 把默认日志写入 path。path 为空时只返回空关闭函数。
// 日志文件权限为 0640，不记录 IP/DNS 等配置明文。
func Setup(path string, debug bool) (func() error, error) {
	if path == "" {
		return func() error { return nil }, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return nil, err
	}

	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	handler := slog.NewTextHandler(io.Writer(f), &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
	return f.Close, nil
}
