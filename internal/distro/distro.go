// Package distro 负责识别发行版，并提供各发行版相关的路径与能力信息。
package distro

import (
	"fmt"
	"strings"
)

// UbuntuLTSVersions 是已验证的 Ubuntu LTS 版本。
// 新增版本时只需在此追加，错误提示与诊断建议会自动同步。
var UbuntuLTSVersions = []string{"20.04", "22.04", "24.04", "26.04"}

// IsSupportedUbuntu 判断版本号是否在支持列表内。
func IsSupportedUbuntu(versionID string) bool {
	for _, v := range UbuntuLTSVersions {
		if v == versionID {
			return true
		}
	}
	return false
}

// UbuntuVersionsText 返回 "20.04、22.04、24.04、26.04" 形式的版本列表。
func UbuntuVersionsText() string { return strings.Join(UbuntuLTSVersions, "、") }

// SupportedSummary 返回人类可读的支持范围，用于错误提示与诊断建议。
func SupportedSummary() string {
	return "CentOS 7、Ubuntu " + UbuntuVersionsText()
}

// Family 表示发行版所属的配置体系。
type Family string

const (
	// FamilyRHEL 使用 /etc/sysconfig/network-scripts 下的 ifcfg 文件。
	FamilyRHEL Family = "rhel"
	// FamilyDebian 使用 /etc/netplan 下的 YAML 文件。
	FamilyDebian Family = "debian"
)

// BondBackend 表示 Bond 的配置后端。
type BondBackend string

const (
	// BackendIfcfg 对应 CentOS 7 的 ifcfg 体系。
	BackendIfcfg BondBackend = "ifcfg"
	// BackendNetplan 对应 Ubuntu 的 netplan 体系。
	BackendNetplan BondBackend = "netplan"
)

// Distro 是识别结果。
type Distro struct {
	// ID 取自 /etc/os-release 的 ID，例如 centos、ubuntu。
	ID string
	// VersionID 取自 /etc/os-release 的 VERSION_ID，例如 7、20.04。
	VersionID string
	// PrettyName 取自 PRETTY_NAME，用于界面展示。
	PrettyName string
	Family     Family
	Backend    BondBackend
}

// DisplayName 返回适合展示的简短名称，例如 "CentOS 7 (ifcfg)"。
func (d Distro) DisplayName() string {
	name := d.ID
	switch d.ID {
	case "centos":
		name = "CentOS"
	case "ubuntu":
		name = "Ubuntu"
	}
	if d.VersionID != "" {
		name = fmt.Sprintf("%s %s", name, d.VersionID)
	}
	if d.Backend != "" {
		name = fmt.Sprintf("%s (%s)", name, d.Backend)
	}
	return name
}

// Supported 表示是否为受支持的发行版。
func (d Distro) Supported() bool {
	return d.Backend != ""
}

// String 实现 fmt.Stringer。
func (d Distro) String() string { return d.DisplayName() }
