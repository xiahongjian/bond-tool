package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"bond-tool/internal/fsutil"
)

// Restore 按快照还原文件：
//   - 快照中原本存在的文件，写回原始内容与权限；
//   - 快照中原本不存在的文件（本次新增），从宿主机删除。
//
// 返回被还原的逻辑路径列表。
func (s *Store) Restore(id string) ([]string, error) {
	m, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dir, m.ID, "files")

	var restored []string
	for _, f := range m.Files {
		host := s.hostOf(f.Path)
		if !f.Existed {
			if err := os.Remove(host); err != nil && !errors.Is(err, os.ErrNotExist) {
				return restored, fmt.Errorf("删除 %s 失败: %w", f.Path, err)
			}
			restored = append(restored, f.Path)
			continue
		}
		if f.SnapshotFile == "" {
			// 符号链接或目录，不做内容还原。
			continue
		}

		data, err := os.ReadFile(filepath.Join(dir, f.SnapshotFile))
		if err != nil {
			return restored, fmt.Errorf("读取快照文件失败 %s: %w", f.SnapshotFile, err)
		}
		if f.SHA256 != "" && fsutil.SHA256Bytes(data) != f.SHA256 {
			return restored, fmt.Errorf("快照文件校验失败: %s", f.Path)
		}
		mode := os.FileMode(f.Mode)
		if mode == 0 {
			mode = 0o644
		}
		if err := fsutil.WriteFileAtomic(host, data, mode); err != nil {
			return restored, fmt.Errorf("还原 %s 失败: %w", f.Path, err)
		}
		restored = append(restored, f.Path)
	}
	return restored, nil
}
