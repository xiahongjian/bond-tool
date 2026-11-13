package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"bond-tool/internal/fsutil"
)

// idRe 限制快照 ID 形态，避免路径穿越。
var idRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}(-[0-9]+)?$`)

// Store 管理快照目录。
type Store struct {
	dir     string
	hostOf  func(string) string
	now     func() time.Time
	version string
}

// NewStore 创建快照仓库。dir 为快照根目录的宿主机路径，
// hostOf 把逻辑路径映射为宿主机路径。
func NewStore(dir string, hostOf func(string) string, toolVersion string) *Store {
	return &Store{
		dir:     dir,
		hostOf:  hostOf,
		now:     time.Now,
		version: toolVersion,
	}
}

// Dir 返回快照根目录。
func (s *Store) Dir() string { return s.dir }

// Create 为给定逻辑路径创建快照，不存在的文件也会记录（Existed=false），
// 以便回滚时删除新增的文件。
func (s *Store) Create(meta Meta, targets []string) (Manifest, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Manifest{}, err
	}
	id, dir, err := s.newSnapshotDir()
	if err != nil {
		return Manifest{}, err
	}
	filesDir := filepath.Join(dir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return Manifest{}, err
	}

	m := Manifest{
		ID:          id,
		CreatedAt:   s.now(),
		Distro:      meta.Distro,
		Operation:   meta.Operation,
		BondName:    meta.BondName,
		Mode:        meta.Mode,
		ToolVersion: s.version,
		Result:      ResultRunning,
	}

	seen := make(map[string]struct{}, len(targets))
	for i, logical := range targets {
		if _, ok := seen[logical]; ok {
			continue
		}
		seen[logical] = struct{}{}

		host := s.hostOf(logical)
		entry := FileEntry{Path: logical}
		info, statErr := os.Lstat(host)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			entry.Existed = false
		case statErr != nil:
			return Manifest{}, statErr
		case info.Mode()&os.ModeSymlink != 0:
			// 符号链接不跟随、不还原原始内容，仅记录存在性。
			entry.Existed = true
		case info.IsDir():
			entry.Existed = true
		default:
			entry.Existed = true
			entry.Mode = uint32(info.Mode().Perm())
			sum, err := fsutil.SHA256File(host)
			if err != nil {
				return Manifest{}, err
			}
			entry.SHA256 = sum
			name := fmt.Sprintf("%03d-%s", i, sanitize(filepath.Base(logical)))
			if err := fsutil.CopyFile(host, filepath.Join(filesDir, name), 0o600); err != nil {
				return Manifest{}, err
			}
			entry.SnapshotFile = name
		}
		m.Files = append(m.Files, entry)
	}

	if err := writeManifest(dir, m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// List 返回按时间倒序排列的快照清单。
func (s *Store) List() ([]Manifest, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	manifests := make([]Manifest, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !idRe.MatchString(e.Name()) {
			continue
		}
		m, err := readManifest(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		manifests = append(manifests, m)
	}
	sort.Slice(manifests, func(i, j int) bool {
		return manifests[i].CreatedAt.After(manifests[j].CreatedAt)
	})
	return manifests, nil
}

// Load 读取指定快照清单。
func (s *Store) Load(id string) (Manifest, error) {
	if !idRe.MatchString(id) {
		return Manifest{}, fmt.Errorf("非法的快照 ID: %s", id)
	}
	return readManifest(filepath.Join(s.dir, id))
}

// UpdateResult 更新快照的执行结果与输出摘要。
func (s *Store) UpdateResult(id, result, output string) error {
	m, err := s.Load(id)
	if err != nil {
		return err
	}
	m.Result = result
	m.Output = output
	return writeManifest(filepath.Join(s.dir, id), m)
}

// Prune 只保留最新的 keep 个快照，返回被删除的 ID。
func (s *Store) Prune(keep int) ([]string, error) {
	if keep <= 0 {
		return nil, nil
	}
	list, err := s.List()
	if err != nil {
		return nil, err
	}
	var removed []string
	for i, m := range list {
		if i < keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.dir, m.ID)); err != nil {
			return removed, err
		}
		removed = append(removed, m.ID)
	}
	return removed, nil
}

// FindOriginals 在历史快照中查找这些逻辑路径的原始内容。
// 返回内容映射与命中的快照 ID；未命中时返回空映射。
func (s *Store) FindOriginals(paths []string) (map[string][]byte, string) {
	want := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		want[p] = struct{}{}
	}

	list, err := s.List()
	if err != nil {
		return nil, ""
	}
	for _, m := range list {
		originals := make(map[string][]byte)
		for _, f := range m.Files {
			if _, ok := want[f.Path]; !ok || !f.Existed || f.SnapshotFile == "" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(s.dir, m.ID, "files", f.SnapshotFile))
			if err != nil {
				continue
			}
			originals[f.Path] = data
		}
		if len(originals) > 0 {
			return originals, m.ID
		}
	}
	return nil, ""
}

// newSnapshotDir 生成不冲突的快照 ID 与目录。
func (s *Store) newSnapshotDir() (string, string, error) {
	base := s.now().Format("20060102-150405")
	for i := 1; i <= 100; i++ {
		id := base
		if i > 1 {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		dir := filepath.Join(s.dir, id)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return id, dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
	return "", "", errors.New("无法创建快照目录：同一秒内快照过多")
}

// sanitize 把文件名处理为安全形式。
func sanitize(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}
