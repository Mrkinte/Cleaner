// Package app 装配扫描器、Docker、回收站与隔离区服务。
package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mrkinte/cleaner/internal/config"
	"github.com/mrkinte/cleaner/internal/diskdb"
	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
	"github.com/mrkinte/cleaner/internal/privsep"
	"github.com/mrkinte/cleaner/internal/quarantine"
	"github.com/mrkinte/cleaner/internal/scan"
)

// Service 在本进程内执行特权操作，要求足够的文件系统权限。
type Service struct {
	layout fnos.Layout
	mover  *quarantine.LocalMover

	docker   fnos.Docker
	junk     fnos.Junk
	disk     fnos.Disk
	targeted fnos.Targeted
	trash    fnos.Trash
	accounts fnos.Accounts

	diskDB *diskdb.DB
	diskMu sync.Mutex
}

// NewService 装配本地特权服务。dataDir 下的 payload 目录存放隔离负载。
func NewService(dataDir string) (*Service, error) {
	layout := fnos.NewLayout()
	mover, err := quarantine.NewLocalMover(dataDir, managedRootPaths(layout))
	if err != nil {
		return nil, err
	}
	diskDB, err := diskdb.Open(filepath.Join(dataDir, "disk.db"))
	if err != nil {
		return nil, err
	}
	runner := platform.NewRunner()
	return &Service{
		layout:   layout,
		mover:    mover,
		docker:   fnos.Docker{Runner: runner},
		junk:     fnos.Junk{Layout: layout},
		disk:     fnos.Disk{Layout: layout},
		targeted: fnos.Targeted{Layout: layout},
		trash:    fnos.Trash{Layout: layout},
		accounts: fnos.Accounts{
			Runner:  runner,
			Volumes: layout.Volumes,
			Sources: installedSources(runner),
		},
		diskDB: diskDB,
	}, nil
}

// Close 释放分析数据库等资源。
func (s *Service) Close() error {
	if s.diskDB == nil {
		return nil
	}
	return s.diskDB.Close()
}

// managedRootPaths 返回所有允许执行清理的目录根。
func managedRootPaths(layout fnos.Layout) []string {
	roots := layout.ManagedRoots()
	paths := make([]string, 0, len(roots))
	for _, root := range roots {
		paths = append(paths, root.Path)
	}
	return paths
}

// NewScanner 依据配置装配扫描器，供命令行使用。
func NewScanner(holder *config.Holder) *scan.Scanner {
	return buildScanner(fnos.NewLayout(), func() map[string]struct{} {
		return holder.Get().WhitelistSet()
	})
}

// NewQuarantine 装配使用本地执行器的隔离区管理器，供命令行使用。
func NewQuarantine(holder *config.Holder) (*quarantine.Manager, error) {
	cfg := holder.Get()
	return quarantine.New(cfg.DataDir, managedRootPaths(fnos.NewLayout()), retentionOf(holder))
}

// NewManagedQuarantine 用给定的执行器装配隔离区管理器。
// 批次索引始终由调用方进程写入，执行器只负责文件移动。
func NewManagedQuarantine(holder *config.Holder, mover quarantine.Mover) *quarantine.Manager {
	batchesDir := filepath.Join(holder.Get().DataDir, "batches")
	return quarantine.NewWithMover(batchesDir, mover, retentionOf(holder))
}

func retentionOf(holder *config.Holder) func() time.Duration {
	return func() time.Duration {
		return time.Duration(holder.Get().QuarantineDays) * 24 * time.Hour
	}
}

// NewDocker 装配 Docker 适配器。
func NewDocker() *fnos.Docker {
	return &fnos.Docker{Runner: platform.NewRunner()}
}

// installedSources 返回按可靠性排序的已安装应用来源。
func installedSources(runner platform.Runner) []fnos.InstalledSource {
	return []fnos.InstalledSource{
		fnos.PostgresSource{Runner: runner},
		fnos.CLISource{Runner: runner},
	}
}

func buildScanner(layout fnos.Layout, whitelist func() map[string]struct{}) *scan.Scanner {
	runner := platform.NewRunner()
	return &scan.Scanner{
		Layout:    layout,
		Sources:   installedSources(runner),
		Process:   fnos.Process{Runner: runner},
		Docker:    fnos.Docker{Runner: runner},
		Systemd:   fnos.Systemd{Runner: runner},
		Trash:     fnos.Trash{Layout: layout},
		Accounts:  fnos.Accounts{Runner: runner, Volumes: layout.Volumes},
		Whitelist: whitelist,
	}
}

func (s *Service) System(_ context.Context) (privsep.SystemInfo, error) {
	roots := s.layout.ManagedRoots()
	infos := make([]privsep.RootInfo, 0, len(roots))
	for _, root := range roots {
		infos = append(infos, privsep.RootInfo{
			Path:     root.Path,
			Category: root.Category,
			Volume:   root.Volume,
			Scope:    root.Scope,
		})
	}

	return privsep.SystemInfo{
		UID:     os.Getuid(),
		IsRoot:  os.Geteuid() == 0,
		Volumes: s.layout.Volumes,
		Roots:   infos,
		Capabilities: map[string]bool{
			"psql":         platform.Available("psql"),
			"docker":       platform.Available("docker"),
			"ss":           platform.Available("ss"),
			"systemctl":    platform.Available("systemctl"),
			"appcenterCli": platform.Available("/usr/trim/bin/appcenter-cli"),
		},
	}, nil
}

func (s *Service) Installed(ctx context.Context) (privsep.InstalledResult, error) {
	apps, source, err := buildScanner(s.layout, nil).LoadInstalled(ctx)
	if err != nil {
		return privsep.InstalledResult{}, err
	}
	return privsep.InstalledResult{Source: source, Apps: apps}, nil
}

func (s *Service) Scan(ctx context.Context, whitelist []string, onProgress func(privsep.Progress)) (*model.Report, error) {
	set := make(map[string]struct{}, len(whitelist))
	for _, name := range whitelist {
		set[name] = struct{}{}
	}

	return buildScanner(s.layout, func() map[string]struct{} { return set }).Run(ctx, func(p scan.Progress) {
		if onProgress != nil {
			onProgress(privsep.Progress{Percent: p.Percent, Message: p.Message})
		}
	})
}

func (s *Service) JunkScan(ctx context.Context, onProgress func(privsep.Progress)) (*model.JunkReport, error) {
	return s.junk.Scan(ctx, func(percent int, message string) {
		if onProgress != nil {
			onProgress(privsep.Progress{Percent: percent, Message: message})
		}
	})
}

func (s *Service) JunkDelete(_ context.Context, paths []string, dryRun bool) (fnos.JunkDeleteResult, error) {
	return s.junk.Delete(paths, dryRun), nil
}

func (s *Service) DeleteAppUsers(ctx context.Context, usernames []string, whitelist []string) (fnos.UserDeleteResult, error) {
	return s.accounts.Delete(ctx, usernames, whitelist)
}

func (s *Service) DiskScan(ctx context.Context, root string, onProgress func(privsep.Progress)) (*model.DiskReport, error) {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()

	return s.diskDB.Scan(ctx, s.disk, root, func(percent int, message string) {
		if onProgress != nil {
			onProgress(privsep.Progress{Percent: percent, Message: message})
		}
	})
}

// DiskWindow 返回指定目录的下钻窗口。
func (s *Service) DiskWindow(_ context.Context, path string, depth int) (model.DiskNode, error) {
	if depth <= 0 {
		depth = fnos.DiskWindowDepth
	}
	return s.diskDB.Window(path, depth)
}

// DiskOverview 返回最近一次完成扫描的概览与根节点窗口。
func (s *Service) DiskOverview(_ context.Context) (model.DiskOverview, error) {
	return s.diskDB.Overview(fnos.DiskWindowDepth)
}

// DiskStatus 返回空间分析持久化数据的简要状态。
func (s *Service) DiskStatus(_ context.Context) (model.DiskStatus, error) {
	return s.diskDB.Status()
}

// DiskChildren 分页查询目录子项。
func (s *Service) DiskChildren(_ context.Context, query model.DiskChildrenQuery) (model.DiskChildrenPage, error) {
	return s.diskDB.Children(query)
}

// DiskTypes 统计指定目录范围内各类型文件的体积与数量。
func (s *Service) DiskTypes(_ context.Context, path string) (model.DiskTypeReport, error) {
	return s.diskDB.Types(path)
}

// DiskTypeFiles 分页查询指定目录范围内某类型的文件。
func (s *Service) DiskTypeFiles(_ context.Context, query model.DiskTypeFilesQuery) (model.DiskTypeFilesPage, error) {
	return s.diskDB.TypeFiles(query)
}

// DiskCategories 返回文件类型分类规则。
func (s *Service) DiskCategories(_ context.Context) (model.DiskCategories, error) {
	return s.diskDB.Categories()
}

// DiskSaveCategories 保存文件类型分类规则并重算文件分类。
func (s *Service) DiskSaveCategories(_ context.Context, categories []model.DiskCategory) (model.DiskCategories, error) {
	return s.diskDB.SaveCategories(categories)
}

// DiskClear 清空空间分析持久化数据。
func (s *Service) DiskClear(_ context.Context) error {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	return s.diskDB.Clear()
}

// DiskMoveToTrash 将指定目录或文件移至回收站。
func (s *Service) DiskMoveToTrash(ctx context.Context, path string) (fnos.MoveToTrashResult, error) {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	return s.trash.MoveToTrash(ctx, path)
}

// TargetedScan 按条件扫描指定父目录。
func (s *Service) TargetedScan(ctx context.Context, query model.TargetedQuery, onProgress func(privsep.Progress)) (*model.TargetedReport, error) {
	return s.targeted.Scan(ctx, query, func(percent int, message string) {
		if onProgress != nil {
			onProgress(privsep.Progress{Percent: percent, Message: message})
		}
	})
}

// TargetedMoveToTrash 批量移至回收站。
func (s *Service) TargetedMoveToTrash(ctx context.Context, paths []string) (fnos.TrashMoveResult, error) {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	return s.trash.MoveToTrashMany(ctx, paths), nil
}

func (s *Service) TrashChildren(_ context.Context, path string) ([]model.TrashEntry, error) {
	return s.trash.Children(path)
}

func (s *Service) TrashPurgePaths(ctx context.Context, paths []string, dryRun bool) (fnos.PurgeResult, error) {
	return s.trash.PurgePaths(ctx, paths, dryRun)
}

func (s *Service) TrashPurgeExpired(ctx context.Context, days int, dryRun bool, now time.Time) (fnos.PurgeResult, error) {
	return s.trash.PurgeOlderThan(ctx, days, dryRun, now)
}

func (s *Service) DockerInspect(ctx context.Context) (fnos.Snapshot, error) {
	return s.docker.Inspect(ctx)
}

func (s *Service) DockerPrune(ctx context.Context, containers, images []string, dryRun bool) (fnos.PruneResult, error) {
	return s.docker.Prune(ctx, containers, images, dryRun)
}

func (s *Service) Plan(ctx context.Context, batchID string, targets []quarantine.Target) ([]quarantine.Entry, []quarantine.Problem, error) {
	return s.mover.Plan(ctx, batchID, targets)
}

func (s *Service) Move(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return s.mover.Move(ctx, entries, onEntry)
}

func (s *Service) Restore(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return s.mover.Restore(ctx, entries, onEntry)
}

func (s *Service) Purge(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return s.mover.Purge(ctx, entries, onEntry)
}
