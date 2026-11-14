// Package render 把与发行版无关的配置翻译成具体文件产物。
//
// 渲染器只返回「文件清单」，不直接落盘，因此 dry-run、diff、备份、
// 原子写入、回滚与 golden 测试可以复用同一条代码路径。
package render

import (
	"fmt"
	"os"

	"bond-tool/internal/distro"
	"bond-tool/internal/model"
)

// FileArtifact 描述一个目标文件。
type FileArtifact struct {
	// Path 是逻辑路径（Linux 绝对路径）。
	Path string
	// Content 是文件内容；Delete 为 true 时忽略。
	Content []byte
	// Mode 是写入后的权限。
	Mode os.FileMode
	// Delete 表示需要移除该文件。
	Delete bool
	// Description 用于界面展示，例如 "Bond 主配置文件"。
	Description string
}

// Renderer 是发行版差异的唯一收敛点。
type Renderer interface {
	// Backend 返回配置后端类型。
	Backend() distro.BondBackend
	// BondConfigPath 返回 Bond 主配置文件的逻辑路径。
	BondConfigPath(bondName string) string
	// Render 生成创建/修改 Bond 所需的全部文件。
	Render(cfg model.BondConfig) ([]FileArtifact, error)
	// RenderDelete 生成删除 Bond 所需的文件变更。
	// originals 是备份快照中保存的原始内容（逻辑路径 -> 内容），
	// 用于把成员口还原成配置 Bond 之前的样子；缺失时写入中性配置。
	RenderDelete(cfg model.BondConfig, originals map[string][]byte) ([]FileArtifact, error)
	// BackupPaths 返回变更前需要备份的既有文件（逻辑路径）。
	BackupPaths(cfg model.BondConfig) []string
	// PrecheckCmds 返回写盘之后、生效之前的校验命令。
	PrecheckCmds() [][]string
	// ApplyCmds 返回使配置生效的命令。
	ApplyCmds() [][]string
	// RemoveDeviceCmds 返回删除 Bond 时需要清理内核网络设备的命令。
	//
	// 仅删除流程使用：systemctl restart network 不会移除已由 bonding 驱动
	// 创建的 netdevice，必须显式 ip link del。Ubuntu 由 netplan apply 负责
	// 移除 netdev，返回 nil。
	RemoveDeviceCmds(bondName string) [][]string
}

// New 按发行版构造渲染器。
func New(d distro.Distro, paths distro.Paths) (Renderer, error) {
	switch d.Backend {
	case distro.BackendIfcfg:
		return &centos7Renderer{paths: paths}, nil
	case distro.BackendNetplan:
		return &ubuntuRenderer{paths: paths}, nil
	default:
		return nil, fmt.Errorf("没有可用的配置渲染器：%s", d.DisplayName())
	}
}
