package apply

import (
	"errors"
	"fmt"
	"os"
	"sort"

	"bond-tool/internal/backup"
	"bond-tool/internal/distro"
	"bond-tool/internal/model"
	"bond-tool/internal/render"
	"bond-tool/internal/validate"
)

// 操作类型。
const (
	OpCreate = backup.OperationCreate
	OpDelete = backup.OperationDelete
)

// Plan 是一次变更的完整计划：目标文件、备份范围、生效命令与差异。
type Plan struct {
	Distro distro.Distro
	Config model.BondConfig
	Op     string
	// ExpectPresent 表示操作完成后 Bond 接口是否应存在。
	ExpectPresent bool

	Artifacts     []render.FileArtifact
	BackupTargets []string
	PrecheckCmds  [][]string
	ApplyCmds     [][]string
	// RemoveCmds 是删除操作在生效前需要执行的内核设备清理命令。
	// 创建流程为空。
	RemoveCmds [][]string
	Diffs      []Diff
	// OriginalsSnapshot 记录删除时用于还原成员口的历史快照。
	OriginalsSnapshot string
}

// NewCreatePlan 构造创建/修改 Bond 的计划。
func NewCreatePlan(d distro.Distro, r render.Renderer, cfg model.BondConfig) (*Plan, error) {
	if err := validate.Config(cfg); err != nil {
		return nil, err
	}
	artifacts, err := r.Render(cfg)
	if err != nil {
		return nil, err
	}

	targets := append([]string(nil), r.BackupPaths(cfg)...)
	for _, a := range artifacts {
		targets = append(targets, a.Path)
	}

	return &Plan{
		Distro:        d,
		Config:        cfg,
		Op:            OpCreate,
		ExpectPresent: true,
		Artifacts:     artifacts,
		BackupTargets: dedupe(targets),
		PrecheckCmds:  r.PrecheckCmds(),
		ApplyCmds:     r.ApplyCmds(),
	}, nil
}

// NewDeletePlan 构造删除 Bond 的计划。
// 成员口配置会优先从历史快照还原，因此需要传入快照仓库。
func NewDeletePlan(d distro.Distro, r render.Renderer, cfg model.BondConfig, store *backup.Store) (*Plan, error) {
	if err := validate.Name(cfg.Name); err != nil {
		return nil, err
	}
	for _, s := range cfg.Slaves {
		if err := validate.InterfaceName(s); err != nil {
			return nil, err
		}
	}

	var originals map[string][]byte
	snapshotID := ""
	if store != nil && len(cfg.Slaves) > 0 {
		originals, snapshotID = store.FindOriginals(r.BackupPaths(cfg))
	}

	artifacts, err := r.RenderDelete(cfg, originals)
	if err != nil {
		return nil, err
	}

	targets := make([]string, 0, len(artifacts))
	for _, a := range artifacts {
		targets = append(targets, a.Path)
	}

	return &Plan{
		Distro:            d,
		Config:            cfg,
		Op:                OpDelete,
		ExpectPresent:     false,
		Artifacts:         artifacts,
		BackupTargets:     dedupe(targets),
		PrecheckCmds:      r.PrecheckCmds(),
		ApplyCmds:         r.ApplyCmds(),
		RemoveCmds:        r.RemoveDeviceCmds(cfg.Name),
		OriginalsSnapshot: snapshotID,
	}, nil
}

// BuildDiffs 读取现有文件并计算差异。
func (p *Plan) BuildDiffs(paths distro.Paths) error {
	diffs := make([]Diff, 0, len(p.Artifacts))
	for _, a := range p.Artifacts {
		host := paths.Host(a.Path)
		d := Diff{Path: a.Path, Mode: a.Mode, Delete: a.Delete}

		oldContent, err := os.ReadFile(host)
		switch {
		case errors.Is(err, os.ErrNotExist):
			d.IsNew = !a.Delete
			oldContent = nil
		case err != nil:
			return fmt.Errorf("读取 %s 失败: %w", a.Path, err)
		}

		if a.Delete {
			if len(oldContent) > 0 {
				d.Lines, d.TooLarge = computeDiff(oldContent, nil)
			}
		} else {
			var tooLarge bool
			d.Lines, tooLarge = computeDiff(oldContent, a.Content)
			d.TooLarge = tooLarge || isBinary(a.Content)
		}
		diffs = append(diffs, d)
	}
	p.Diffs = diffs
	return nil
}

// HasChanges 表示计划中是否存在实际变更。
func (p *Plan) HasChanges() bool {
	for _, d := range p.Diffs {
		if !d.Unchanged() {
			return true
		}
	}
	return len(p.Diffs) == 0
}

// AffectedFiles 返回受影响的逻辑路径列表。
func (p *Plan) AffectedFiles() []string {
	out := make([]string, 0, len(p.Artifacts))
	for _, a := range p.Artifacts {
		out = append(out, a.Path)
	}
	sort.Strings(out)
	return out
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok || s == "" {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
