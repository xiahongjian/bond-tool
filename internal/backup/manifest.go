// Package backup 负责配置文件快照、清单与还原。
package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// 操作类型。
const (
	OperationCreate  = "create"
	OperationDelete  = "delete"
	OperationRestore = "restore"
)

// 快照结果。
const (
	ResultSuccess    = "success"
	ResultRolledBack = "rolled_back"
	ResultRunning    = "running"
)

// FileEntry 描述一个被备份的文件。
type FileEntry struct {
	// Path 是逻辑路径。
	Path string `json:"path"`
	// Existed 表示备份时文件是否存在。
	Existed bool `json:"existed"`
	// Mode 是原始权限。
	Mode uint32 `json:"mode,omitempty"`
	// SHA256 是原始内容摘要。
	SHA256 string `json:"sha256,omitempty"`
	// SnapshotFile 是快照目录内的相对文件名。
	SnapshotFile string `json:"snapshot_file,omitempty"`
}

// Manifest 是快照清单。
type Manifest struct {
	ID          string      `json:"id"`
	CreatedAt   time.Time   `json:"created_at"`
	Distro      string      `json:"distro"`
	Operation   string      `json:"operation"`
	BondName    string      `json:"bond_name"`
	Mode        string      `json:"mode,omitempty"`
	ToolVersion string      `json:"tool_version"`
	Files       []FileEntry `json:"files"`
	// Result 记录该次操作的结果：success / rolled_back / running。
	Result string `json:"result,omitempty"`
	// Output 记录生效命令的输出摘要。
	Output string `json:"output,omitempty"`
}

// Meta 是创建快照时提供的上下文。
type Meta struct {
	Distro      string
	Operation   string
	BondName    string
	Mode        string
	ToolVersion string
}

// writeManifest 把清单写入快照目录。
func writeManifest(dir string, m Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o640)
}

// readManifest 从快照目录读取清单。
func readManifest(dir string) (Manifest, error) {
	var m Manifest
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	return m, nil
}
