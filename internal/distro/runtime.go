package distro

import (
	"errors"
	"os"
	"os/exec"
)

// CheckRoot 校验当前进程是否以 root 运行。
func CheckRoot() error {
	if os.Geteuid() != 0 {
		return errors.New("此程序需要以 root 权限运行，请使用 sudo")
	}
	return nil
}

// HasCommand 判断命令是否在 PATH 中。
func HasCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
