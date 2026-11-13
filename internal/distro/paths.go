package distro

import (
	"path/filepath"
	"strings"
)

// Paths 统一提供「逻辑路径」与其在宿主机上的真实路径。
//
// 逻辑路径始终是 Linux 风格的绝对路径，用于渲染产物与界面展示；
// Root 非空时（测试环境），Host 会把逻辑路径映射到 Root 之下，
// 这样在 Windows 开发机上也能完整跑通写盘与备份逻辑。
type Paths struct {
	Root string
}

// 逻辑路径定义。
const (
	pathOSRelease   = "/etc/os-release"
	pathNetplanDir  = "/etc/netplan"
	pathIfcfgDir    = "/etc/sysconfig/network-scripts"
	pathCloudCfg    = "/etc/cloud/cloud.cfg.d"
	pathStateDir    = "/var/lib/bond-tool"
	pathBackupDir   = "/var/lib/bond-tool/backups"
	pathLockFile    = "/var/lib/bond-tool/lock"
	pathLogFile     = "/var/log/bond-tool.log"
	pathSysClassNet = "/sys/class/net"
	pathProcBonding = "/proc/net/bonding"
)

// OSRelease 返回 /etc/os-release 逻辑路径。
func (p Paths) OSRelease() string { return pathOSRelease }

// NetplanDir 返回 netplan 配置目录逻辑路径。
func (p Paths) NetplanDir() string { return pathNetplanDir }

// IfcfgDir 返回 CentOS ifcfg 配置目录逻辑路径。
func (p Paths) IfcfgDir() string { return pathIfcfgDir }

// CloudCfgDir 返回 cloud-init 配置目录逻辑路径。
func (p Paths) CloudCfgDir() string { return pathCloudCfg }

// StateDir 返回工具状态目录逻辑路径。
func (p Paths) StateDir() string { return pathStateDir }

// BackupDir 返回快照根目录逻辑路径。
func (p Paths) BackupDir() string { return pathBackupDir }

// LockFile 返回进程锁文件逻辑路径。
func (p Paths) LockFile() string { return pathLockFile }

// LogFile 返回日志文件逻辑路径。
func (p Paths) LogFile() string { return pathLogFile }

// SysClassNet 返回 sysfs 网口目录逻辑路径。
func (p Paths) SysClassNet() string { return pathSysClassNet }

// ProcBonding 返回 /proc/net/bonding 逻辑路径。
func (p Paths) ProcBonding() string { return pathProcBonding }

// Host 把逻辑路径映射为宿主机可访问的路径。
func (p Paths) Host(logical string) string {
	if p.Root == "" {
		return logical
	}
	return filepath.Join(p.Root, filepath.FromSlash(strings.TrimPrefix(logical, "/")))
}

// HostOSRelease 返回 os-release 的宿主机路径。
func (p Paths) HostOSRelease() string { return p.Host(p.OSRelease()) }

// HostBackupDir 返回快照根目录的宿主机路径。
func (p Paths) HostBackupDir() string { return p.Host(p.BackupDir()) }

// HostLockFile 返回锁文件的宿主机路径。
func (p Paths) HostLockFile() string { return p.Host(p.LockFile()) }

// HostSysClassNet 返回 sysfs 网口目录的宿主机路径。
func (p Paths) HostSysClassNet() string { return p.Host(p.SysClassNet()) }

// HostProcBonding 返回 /proc/net/bonding 的宿主机路径。
func (p Paths) HostProcBonding() string { return p.Host(p.ProcBonding()) }
