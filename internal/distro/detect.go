package distro

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// ErrUnsupported 表示当前系统不在支持范围内。
var ErrUnsupported = errors.New("不支持的操作系统")

// ParseOSRelease 解析 /etc/os-release 内容为键值表。
// 兼容 `KEY=value`、`KEY="value"`、`KEY='value'` 三种写法。
func ParseOSRelease(content string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		fields[key] = value
	}
	return fields
}

// Resolve 根据 os-release 的键值表判断受支持的发行版。
func Resolve(fields map[string]string) (Distro, error) {
	d := Distro{
		ID:         strings.ToLower(strings.TrimSpace(fields["ID"])),
		VersionID:  strings.TrimSpace(fields["VERSION_ID"]),
		PrettyName: fields["PRETTY_NAME"],
	}

	switch d.ID {
	case "centos":
		if majorVersion(d.VersionID) != "7" {
			return d, fmt.Errorf("%w：仅支持 CentOS 7，当前为 CentOS %s", ErrUnsupported, valueOr(d.VersionID, "未知版本"))
		}
		d.Family = FamilyRHEL
		d.Backend = BackendIfcfg
	case "ubuntu":
		switch d.VersionID {
		case "20.04", "22.04":
			d.Family = FamilyDebian
			d.Backend = BackendNetplan
		default:
			return d, fmt.Errorf("%w：仅支持 Ubuntu 20.04 / 22.04，当前为 Ubuntu %s", ErrUnsupported, valueOr(d.VersionID, "未知版本"))
		}
	default:
		return d, fmt.Errorf("%w：仅支持 CentOS 7、Ubuntu 20.04、Ubuntu 22.04，当前系统 ID=%s VERSION_ID=%s",
			ErrUnsupported, valueOr(d.ID, "unknown"), valueOr(d.VersionID, "unknown"))
	}

	return d, nil
}

// Detect 读取指定根目录下的 /etc/os-release 并识别发行版。
// root 为空表示使用真实根目录；测试可传入临时目录。
func Detect(root string) (Distro, error) {
	if runtime.GOOS != "linux" && root == "" {
		return Distro{}, fmt.Errorf("%w：本工具只能在 Linux 上运行", ErrUnsupported)
	}
	path := Paths{Root: root}.HostOSRelease()
	content, err := os.ReadFile(path)
	if err != nil {
		return Distro{}, fmt.Errorf("无法读取 %s: %w", path, err)
	}
	return Resolve(ParseOSRelease(string(content)))
}

// majorVersion 提取主版本号，例如 7.9 -> 7。
func majorVersion(v string) string {
	if i := strings.IndexByte(v, '.'); i >= 0 {
		return v[:i]
	}
	return v
}

func valueOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
