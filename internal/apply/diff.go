package apply

import (
	"bytes"
	"os"
	"strings"
)

// LineKind 表示 diff 行的类型。
type LineKind int

const (
	// LineContext 是未变化的上下文行。
	LineContext LineKind = iota
	// LineAdd 是新增行。
	LineAdd
	// LineDel 是删除行。
	LineDel
)

// DiffLine 是一行 diff。
type DiffLine struct {
	Kind LineKind
	Text string
}

// Marker 返回该行前缀符号。
func (l DiffLine) Marker() string {
	switch l.Kind {
	case LineAdd:
		return "+"
	case LineDel:
		return "-"
	default:
		return " "
	}
}

// Diff 描述一个文件的变更。
type Diff struct {
	Path   string
	Mode   os.FileMode
	Delete bool
	IsNew  bool
	// Lines 是行级变更；TooLarge 为 true 时内容过大不做行级对比。
	Lines    []DiffLine
	TooLarge bool
	Binary   bool
}

// Stats 返回新增与删除的行数。
func (d Diff) Stats() (added, removed int) {
	for _, l := range d.Lines {
		switch l.Kind {
		case LineAdd:
			added++
		case LineDel:
			removed++
		}
	}
	return added, removed
}

// Unchanged 表示文件内容与目标一致。
func (d Diff) Unchanged() bool {
	return !d.IsNew && !d.Delete && !d.TooLarge && !d.Binary && len(d.Lines) == 0
}

// maxDiffCells 限制 LCS 表规模，避免超大文件拖垮内存。
const maxDiffCells = 4_000_000

// isBinary 判断内容是否包含 NUL 字节。
func isBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}

// computeDiff 计算行级 diff。第二返回值表示内容过大无法对比。
func computeDiff(oldContent, newContent []byte) ([]DiffLine, bool) {
	if bytes.IndexByte(oldContent, 0) >= 0 || bytes.IndexByte(newContent, 0) >= 0 {
		return nil, false
	}
	oldLines := splitLines(oldContent)
	newLines := splitLines(newContent)
	if len(oldLines)*len(newLines) > maxDiffCells {
		return nil, true
	}
	return lineDiff(oldLines, newLines), false
}

func splitLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	s := strings.TrimSuffix(string(content), "\n")
	return strings.Split(s, "\n")
}

// lineDiff 用 LCS 计算最简行级差异。
func lineDiff(oldLines, newLines []string) []DiffLine {
	n, m := len(oldLines), len(newLines)
	// lcs[i][j] 表示 oldLines[i:] 与 newLines[j:] 的最长公共子序列长度。
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case oldLines[i] == newLines[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	lines := make([]DiffLine, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case oldLines[i] == newLines[j]:
			lines = append(lines, DiffLine{Kind: LineContext, Text: oldLines[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			lines = append(lines, DiffLine{Kind: LineDel, Text: oldLines[i]})
			i++
		default:
			lines = append(lines, DiffLine{Kind: LineAdd, Text: newLines[j]})
			j++
		}
	}
	for ; i < n; i++ {
		lines = append(lines, DiffLine{Kind: LineDel, Text: oldLines[i]})
	}
	for ; j < m; j++ {
		lines = append(lines, DiffLine{Kind: LineAdd, Text: newLines[j]})
	}
	return lines
}
