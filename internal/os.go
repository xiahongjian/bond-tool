package internal

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// IsCentOS7 检查当前系统是否为CentOS 7
func IsCentOS7() error {
	if runtime.GOOS != "linux" {
		return errors.New("只支持 CentOS 7")
	}
	// 读取 /etc/os-release 文件
	content, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return fmt.Errorf("无法读取系统信息")
	}

	lines := strings.Split(string(content), "\n")
	isCentOS7 := false

	for _, line := range lines {
		if strings.HasPrefix(line, "NAME=") {
			if strings.Contains(line, "CentOS Linux") {
				isCentOS7 = true
			}
		} else if strings.HasPrefix(line, "VERSION_ID=") {
			if strings.Contains(line, "7") {
				isCentOS7 = true
			}
		}
	}

	if !isCentOS7 {
		return fmt.Errorf("只支持 CentOS 7")
	}

	return nil
}

func CheckUser() error {
	if os.Geteuid() != 0 {
		return errors.New("此程序需要以 root 权限运行")
	}
	return nil
}
