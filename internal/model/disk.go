package model

import "time"

// InvalidError 表示用户输入校验失败。
type InvalidError struct {
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

// DiskNode 是空间分析树中的一个节点。
// ItemCount 表示子树内的文件与目录总数，不包含节点自身。
type DiskNode struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	SizeBytes int64      `json:"sizeBytes"`
	ItemCount int        `json:"itemCount"`
	ModTime   time.Time  `json:"modTime"`
	IsDir     bool       `json:"isDir"`
	Children  []DiskNode `json:"children,omitempty"`
}

// DiskReport 是一次空间分析扫描的结果。
type DiskReport struct {
	ID         string     `json:"id"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt time.Time  `json:"finishedAt"`
	Roots      []DiskNode `json:"roots"`
	TotalBytes int64      `json:"totalBytes"`
	TotalCount int        `json:"totalCount"`
	Warnings   []string   `json:"warnings"`
}

// DiskSnapshot 是一次空间分析扫描的持久化记录。
type DiskSnapshot struct {
	ID         int64     `json:"id"`
	Root       string    `json:"root"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	TotalBytes int64     `json:"totalBytes"`
	TotalCount int       `json:"totalCount"`
	Warnings   []string  `json:"warnings,omitempty"`
	Message    string    `json:"message,omitempty"`
}

// DiskOverview 是空间分析持久化数据的概览。
type DiskOverview struct {
	Scanned     bool          `json:"scanned"`
	Snapshot    *DiskSnapshot `json:"snapshot,omitempty"`
	Report      *DiskReport   `json:"report,omitempty"`
	DBSizeBytes int64         `json:"dbSizeBytes"`
}

// DiskStatus 是空间分析持久化数据的简要状态，不包含目录树。
type DiskStatus struct {
	Scanned     bool          `json:"scanned"`
	Snapshot    *DiskSnapshot `json:"snapshot,omitempty"`
	DBSizeBytes int64         `json:"dbSizeBytes"`
}

// DiskChildrenQuery 是目录子项的分页查询条件。
type DiskChildrenQuery struct {
	Path   string `json:"path"`
	Sort   string `json:"sort"`
	Desc   bool   `json:"desc"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// DiskChildrenPage 是目录子项的分页结果。
type DiskChildrenPage struct {
	Parent DiskNode   `json:"parent"`
	Items  []DiskNode `json:"items"`
	Total  int        `json:"total"`
}

// DiskTypeStat 是某种类型文件的体积与数量统计。
type DiskTypeStat struct {
	Category  string `json:"category"`
	SizeBytes int64  `json:"sizeBytes"`
	Count     int    `json:"count"`
}

// DiskTypeReport 是指定目录范围内按文件类型汇总的结果。
type DiskTypeReport struct {
	Path       string         `json:"path"`
	TotalBytes int64          `json:"totalBytes"`
	TotalCount int            `json:"totalCount"`
	Types      []DiskTypeStat `json:"types"`
}

// DiskTypeFilesQuery 是某类型文件列表的分页查询条件。
type DiskTypeFilesQuery struct {
	Path     string `json:"path"`
	Category string `json:"category"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
}

// DiskTypeFilesPage 是某类型文件列表的分页结果。
type DiskTypeFilesPage struct {
	Items []DiskNode `json:"items"`
	Total int        `json:"total"`
}

// DiskCategory 是文件类型分类规则。
type DiskCategory struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Exts  []string `json:"exts"`
	Color string   `json:"color"`
}

// DiskCategories 是文件类型分类规则集合。
type DiskCategories struct {
	Categories []DiskCategory `json:"categories"`
}
