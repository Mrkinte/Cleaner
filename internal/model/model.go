// Package model 定义跨层共享的领域模型。
package model

import "time"

// Risk 表示一个条目的处置风险等级。
type Risk string

const (
	// RiskSafe 未发现在用迹象。
	RiskSafe Risk = "safe"
	// RiskReview 存在在用迹象，需要人工确认。
	RiskReview Risk = "review"
	// RiskForbidden 已安装或命中白名单，禁止删除。
	RiskForbidden Risk = "forbidden"
)

// Item 是一个扫描到的应用目录条目。
type Item struct {
	Path      string    `json:"path"`
	AppName   string    `json:"appName"`
	Category  string    `json:"category"`
	Scope     string    `json:"scope"`
	Volume    string    `json:"volume"`
	SizeBytes int64     `json:"sizeBytes"`
	ModTime   time.Time `json:"modTime"`
	Owner     string    `json:"owner"`
	Risk      Risk      `json:"risk"`
	Reasons   []string  `json:"reasons"`
}

// AppUser 是应用安装时创建的系统用户。
type AppUser struct {
	Username  string   `json:"username"`
	UID       int      `json:"uid"`
	Groups    []string `json:"groups"`
	Groupname string   `json:"groupname,omitempty"`
	Home      string   `json:"home"`
	Shell     string   `json:"shell"`
	AppName   string   `json:"appName,omitempty"`
	Risk      Risk     `json:"risk"`
	Reasons   []string `json:"reasons"`
}

// InstalledApp 是应用中心权威清单中的一条记录。
type InstalledApp struct {
	Name    string `json:"name"`
	Display string `json:"display"`
	Version string `json:"version"`
	Status  string `json:"status"`
	Source  string `json:"source"`
}

// TrashEntry 是回收站中的条目。
type TrashEntry struct {
	Path         string    `json:"path"`
	OriginalPath string    `json:"originalPath"`
	Volume       string    `json:"volume"`
	UserID       string    `json:"userId"`
	Name         string    `json:"name"`
	IsDir        bool      `json:"isDir"`
	SizeBytes    int64     `json:"sizeBytes"`
	ModTime      time.Time `json:"modTime"`
}

// Stats 是报告的汇总统计。
type Stats struct {
	ResidualCount int   `json:"residualCount"`
	ResidualBytes int64 `json:"residualBytes"`
	TrashCount    int   `json:"trashCount"`
	TrashBytes    int64 `json:"trashBytes"`
	DockerCount   int   `json:"dockerCount"`
	DockerBytes   int64 `json:"dockerBytes"`
}

// DockerKind 是 Docker 资源类型。
type DockerKind string

const (
	DockerContainer DockerKind = "container"
	DockerImage     DockerKind = "image"
	DockerVolume    DockerKind = "volume"
)

// DockerResource 是一个可回收的 Docker 资源。
// 数据卷仅作展示，始终标记为 forbidden。
type DockerResource struct {
	Kind      DockerKind `json:"kind"`
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Image     string     `json:"image,omitempty"`
	Status    string     `json:"status,omitempty"`
	SizeBytes int64      `json:"sizeBytes"`
	Risk      Risk       `json:"risk"`
	Reasons   []string   `json:"reasons"`
}

// Report 是一次完整扫描的结果。
type Report struct {
	ID         string           `json:"id"`
	StartedAt  time.Time        `json:"startedAt"`
	FinishedAt time.Time        `json:"finishedAt"`
	Volumes    []string         `json:"volumes"`
	Installed  []InstalledApp   `json:"installed"`
	Items      []Item           `json:"items"`
	Users      []AppUser        `json:"users"`
	Docker     []DockerResource `json:"docker"`
	Trash      []TrashEntry     `json:"trash"`
	Warnings   []string         `json:"warnings"`
	Stats      Stats            `json:"stats"`
}

// JunkKind 是跨系统垃圾文件的来源类型。
type JunkKind string

const (
	JunkWindowsThumb   JunkKind = "windows-thumb"
	JunkWindowsIni     JunkKind = "windows-ini"
	JunkMacFinder      JunkKind = "macos-finder"
	JunkMacAppleDouble JunkKind = "macos-appledouble"
	JunkMacMeta        JunkKind = "macos-meta"
	JunkMacIndex       JunkKind = "macos-index"
	JunkLinuxMeta      JunkKind = "linux-meta"
)

// JunkEntry 是一个扫描到的系统垃圾文件或元数据目录。
type JunkEntry struct {
	Path      string    `json:"path"`
	Name      string    `json:"name"`
	Kind      JunkKind  `json:"kind"`
	Volume    string    `json:"volume"`
	SizeBytes int64     `json:"sizeBytes"`
	IsDir     bool      `json:"isDir"`
	ModTime   time.Time `json:"modTime"`
}

// JunkReport 是一次垃圾文件扫描的结果。
type JunkReport struct {
	ID           string      `json:"id"`
	StartedAt    time.Time   `json:"startedAt"`
	FinishedAt   time.Time   `json:"finishedAt"`
	Volumes      []string    `json:"volumes"`
	Entries      []JunkEntry `json:"entries"`
	Warnings     []string    `json:"warnings"`
	Skipped      []JunkSkip  `json:"skipped"`
	SkippedCount int         `json:"skippedCount"`
	TotalCount   int         `json:"totalCount"`
	TotalBytes   int64       `json:"totalBytes"`
}

// JunkSkip 是名称命中但内容校验未通过的条目。
type JunkSkip struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
}
