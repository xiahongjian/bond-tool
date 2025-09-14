package internal

import (
	"fmt"
	"os/exec"
	"strings"
)

func GetPhysicalInterfaceNames() ([]string, error) {
	cmd := exec.Command("sh", "-c", "ls /sys/class/net | grep -E '^eth[0-9]+|^enp[0-9]+s[0-9]+|^ens[0-9]+'")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("无法获取网口列表")
	}

	interfaces := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(interfaces) == 0 {
		return nil, fmt.Errorf("未找到物理网口")
	}

	return interfaces, nil
}
