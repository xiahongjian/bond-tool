package main

import (
	"bond-tool/colors"
	. "bond-tool/internal"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"os"
)

func main() {
	// 支持centos 7
	if err := IsCentOS7(); err != nil {
		fmt.Println(colors.ErrorStyle.Render("错误: " + err.Error()))
		os.Exit(1)
	}

	//检查是否以 root 权限运行
	if err := CheckUser(); err != nil {
		fmt.Println(colors.ErrorStyle.Render("错误: " + err.Error()))
		os.Exit(1)
	}

	// 初始化 Bubble Tea 程序
	p := tea.NewProgram(InitialModel(), tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		fmt.Println(colors.ErrorStyle.Render("错误: " + err.Error()))
		os.Exit(1)
	}
}
