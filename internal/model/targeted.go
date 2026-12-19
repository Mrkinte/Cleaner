package model

import "time"

// TargetedTarget 是定向清理的匹配对象类型。
const (
	TargetedTargetFile = "file"
	TargetedTargetDir  = "dir"
	TargetedTargetBoth = "both"
)

// TargetedQuery 是定向清理筛选条件，大小与日期边界为 0 表示不限。
type TargetedQuery struct {
	Root         string   `json:"root"`
	Patterns     []string `json:"patterns"`
	Excludes     []string `json:"excludes"`
	Target       string   `json:"target"`
	MinSize      int64    `json:"minSize"`
	MaxSize      int64    `json:"maxSize"`
	CreatedFrom  int64    `json:"createdFrom"`
	CreatedTo    int64    `json:"createdTo"`
	ModifiedFrom int64    `json:"modifiedFrom"`
	ModifiedTo   int64    `json:"modifiedTo"`
	MaxDepth     int      `json:"maxDepth"`
	SkipHidden   bool     `json:"skipHidden"`
}

// TargetedEntry 是定向清理扫描到的条目。
type TargetedEntry struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	IsDir      bool      `json:"isDir"`
	SizeBytes  int64     `json:"sizeBytes"`
	CreatedAt  time.Time `json:"createdAt"`
	ModifiedAt time.Time `json:"modifiedAt"`
}

// TargetedReport 是一次定向清理扫描的结果。
type TargetedReport struct {
	ID         string          `json:"id"`
	StartedAt  time.Time       `json:"startedAt"`
	FinishedAt time.Time       `json:"finishedAt"`
	Query      TargetedQuery   `json:"query"`
	Entries    []TargetedEntry `json:"entries,omitempty"`
	TotalCount int             `json:"totalCount"`
	TotalBytes int64           `json:"totalBytes"`
	Truncated  bool            `json:"truncated"`
	Warnings   []string        `json:"warnings"`
}

// Summary 返回不含条目明细的报告副本。
func (r *TargetedReport) Summary() TargetedReport {
	next := *r
	next.Entries = nil
	return next
}

// TargetedEntryPage 是定向清理结果的分页数据。
type TargetedEntryPage struct {
	Items []TargetedEntry `json:"items"`
	Total int             `json:"total"`
}
