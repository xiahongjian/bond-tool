package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "backups")
	s := NewStore(dir, func(logical string) string {
		return filepath.Join(root, filepath.FromSlash(logical[1:]))
	}, "test-version")
	return s, root
}

func hostOf(root, logical string) string {
	return filepath.Join(root, filepath.FromSlash(logical[1:]))
}

func writeHost(t *testing.T, root, logical, content string) {
	t.Helper()
	path := hostOf(root, logical)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCreateAndRestore(t *testing.T) {
	s, root := newTestStore(t)
	const bondPath = "/etc/netplan/60-bond-bond0.yaml"
	const slavePath = "/etc/netplan/50-cloud-init.yaml"
	writeHost(t, root, bondPath, "old-bond\n")
	// slavePath 不存在，用于验证回滚时会被删除。

	m, err := s.Create(Meta{Distro: "Ubuntu", Operation: OperationCreate, BondName: "bond0", Mode: "802.3ad"}, []string{bondPath, slavePath})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID == "" {
		t.Fatal("快照 ID 不能为空")
	}
	if len(m.Files) != 2 {
		t.Fatalf("应记录 2 个文件，实际 %d", len(m.Files))
	}
	if !m.Files[0].Existed || m.Files[0].SHA256 == "" {
		t.Fatalf("已存在文件应记录摘要: %+v", m.Files[0])
	}
	if m.Files[1].Existed {
		t.Fatalf("不存在的文件应标记 Existed=false: %+v", m.Files[1])
	}

	// 变更现场：修改已存在文件，并新建原本不存在的文件。
	writeHost(t, root, bondPath, "new-bond\n")
	writeHost(t, root, slavePath, "new-slave\n")

	restored, err := s.Restore(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != 2 {
		t.Fatalf("应还原 2 个文件，实际 %v", restored)
	}

	data, err := os.ReadFile(hostOf(root, bondPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old-bond\n" {
		t.Fatalf("内容未还原: %q", data)
	}
	if _, err := os.Stat(hostOf(root, slavePath)); !os.IsNotExist(err) {
		t.Fatal("原本不存在的文件应被删除")
	}
}

func TestRestoreRejectsTamperedSnapshot(t *testing.T) {
	s, root := newTestStore(t)
	const p = "/etc/netplan/60-bond-bond0.yaml"
	writeHost(t, root, p, "old\n")

	m, err := s.Create(Meta{}, []string{p})
	if err != nil {
		t.Fatal(err)
	}
	// 篡改快照内容，还原时应校验失败。
	snap := filepath.Join(s.Dir(), m.ID, "files", m.Files[0].SnapshotFile)
	if err := os.WriteFile(snap, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(m.ID); err == nil {
		t.Fatal("校验和不匹配时应返回错误")
	}
}

func TestListAndPrune(t *testing.T) {
	s, root := newTestStore(t)
	base := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		offset := time.Duration(i) * time.Second
		s.now = func() time.Time { return base.Add(offset) }
		if _, err := s.Create(Meta{BondName: "bond0"}, []string{"/etc/x"}); err != nil {
			t.Fatal(err)
		}
	}
	// 确保目录真实存在于 root 下，便于断言。
	_ = root

	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("应有 3 个快照，实际 %d", len(list))
	}
	if !list[0].CreatedAt.After(list[2].CreatedAt) {
		t.Fatal("列表应按时间倒序")
	}

	removed, err := s.Prune(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("应删除 1 个快照，实际 %v", removed)
	}
	list, _ = s.List()
	if len(list) != 2 {
		t.Fatalf("修剪后应剩 2 个，实际 %d", len(list))
	}
}

func TestFindOriginals(t *testing.T) {
	s, root := newTestStore(t)
	const p = "/etc/sysconfig/network-scripts/ifcfg-eth0"
	writeHost(t, root, p, "original\n")
	if _, err := s.Create(Meta{Operation: OperationCreate}, []string{p}); err != nil {
		t.Fatal(err)
	}

	originals, id := s.FindOriginals([]string{p})
	if id == "" {
		t.Fatal("应命中快照")
	}
	if string(originals[p]) != "original\n" {
		t.Fatalf("原始内容不符: %q", originals[p])
	}

	nothing, id := s.FindOriginals([]string{"/etc/not-exist"})
	if id != "" || len(nothing) != 0 {
		t.Fatalf("不应命中: %v %q", nothing, id)
	}
}

func TestUpdateResult(t *testing.T) {
	s, _ := newTestStore(t)
	m, err := s.Create(Meta{}, []string{"/etc/x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateResult(m.ID, ResultRolledBack, "boom"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Result != ResultRolledBack || got.Output != "boom" {
		t.Fatalf("结果未更新: %+v", got)
	}
}

func TestLoadRejectsInvalidID(t *testing.T) {
	s, _ := newTestStore(t)
	if _, err := s.Load("../../etc"); err == nil {
		t.Fatal("非法 ID 应被拒绝")
	}
}
