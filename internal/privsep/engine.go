// Package privsep 定义特权操作的执行契约，以及基于 Unix Socket 的远程实现。
//
// serve 以包用户运行，扫描与删除交给 root 的 helper；本地模式与 Socket 客户端
// 共用同一份 Engine 契约。
package privsep

import (
	"context"
	"errors"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/quarantine"
)

// ErrUnavailable 表示特权执行器不可达。
var ErrUnavailable = errors.New("特权执行器不可用")

// Engine 是 Web 进程可见的全部特权操作。
type Engine interface {
	quarantine.Mover

	System(ctx context.Context) (SystemInfo, error)
	Installed(ctx context.Context) (InstalledResult, error)
	Scan(ctx context.Context, whitelist []string, onProgress func(Progress)) (*model.Report, error)
	JunkScan(ctx context.Context, onProgress func(Progress)) (*model.JunkReport, error)
	JunkDelete(ctx context.Context, paths []string, dryRun bool) (fnos.JunkDeleteResult, error)
	DeleteAppUsers(ctx context.Context, usernames []string, whitelist []string) (fnos.UserDeleteResult, error)
	DiskScan(ctx context.Context, root string, onProgress func(Progress)) (*model.DiskReport, error)
	DiskWindow(ctx context.Context, path string, depth int) (model.DiskNode, error)
	DiskOverview(ctx context.Context) (model.DiskOverview, error)
	DiskStatus(ctx context.Context) (model.DiskStatus, error)
	DiskChildren(ctx context.Context, query model.DiskChildrenQuery) (model.DiskChildrenPage, error)
	DiskTypes(ctx context.Context, path string) (model.DiskTypeReport, error)
	DiskTypeFiles(ctx context.Context, query model.DiskTypeFilesQuery) (model.DiskTypeFilesPage, error)
	DiskCategories(ctx context.Context) (model.DiskCategories, error)
	DiskSaveCategories(ctx context.Context, categories []model.DiskCategory) (model.DiskCategories, error)
	DiskClear(ctx context.Context) error
	DiskMoveToTrash(ctx context.Context, path string) (fnos.MoveToTrashResult, error)
	TargetedScan(ctx context.Context, query model.TargetedQuery, onProgress func(Progress)) (*model.TargetedReport, error)
	TargetedMoveToTrash(ctx context.Context, paths []string) (fnos.TrashMoveResult, error)
	TrashChildren(ctx context.Context, path string) ([]model.TrashEntry, error)
	TrashPurgePaths(ctx context.Context, paths []string, dryRun bool) (fnos.PurgeResult, error)
	TrashPurgeExpired(ctx context.Context, days int, dryRun bool, now time.Time) (fnos.PurgeResult, error)
	DockerInspect(ctx context.Context) (fnos.Snapshot, error)
	DockerPrune(ctx context.Context, containers, images []string, dryRun bool) (fnos.PruneResult, error)
}

// Progress 是一次长任务的进度。
type Progress struct {
	Percent int    `json:"percent"`
	Message string `json:"message"`
}

// RootInfo 描述一个受管目录集合。
type RootInfo struct {
	Path     string `json:"path"`
	Category string `json:"category"`
	Volume   string `json:"volume"`
	Scope    string `json:"scope"`
}

// SystemInfo 描述特权执行器所处的环境。
type SystemInfo struct {
	UID          int             `json:"uid"`
	IsRoot       bool            `json:"isRoot"`
	Volumes      []string        `json:"volumes"`
	Roots        []RootInfo      `json:"roots"`
	Capabilities map[string]bool `json:"capabilities"`
}

// InstalledResult 是权威清单及其来源。
type InstalledResult struct {
	Source string               `json:"source"`
	Apps   []model.InstalledApp `json:"apps"`
}
