// Package app 装配扫描器、Docker、回收站与隔离区服务。
package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/mrkinte/cleaner/internal/config"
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

	docker fnos.Docker
	junk   fnos.Junk
	trash  fnos.Trash
}

// NewService 装配本地特权服务。dataDir 下的 payload 目录存放隔离负载。
func NewService(dataDir string) (*Service, error) {
	layout := fnos.NewLayout()
	mover, err := quarantine.NewLocalMover(dataDir, managedRootPaths(layout))
	if err != nil {
		return nil, err
	}
	return &Service{
		layout: layout,
		mover:  mover,
		docker: fnos.Docker{Runner: platform.NewRunner()},
		junk:   fnos.Junk{Layout: layout},
		trash:  fnos.Trash{Layout: layout},
	}, nil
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

func buildScanner(layout fnos.Layout, whitelist func() map[string]struct{}) *scan.Scanner {
	runner := platform.NewRunner()
	return &scan.Scanner{
		Layout: layout,
		// 权威清单来源按可靠性排序，前面的失败时自动降级到后者。
		Sources: []fnos.InstalledSource{
			fnos.PostgresSource{Runner: runner},
			fnos.CLISource{Runner: runner},
		},
		Process:   fnos.Process{Runner: runner},
		Docker:    fnos.Docker{Runner: runner},
		Systemd:   fnos.Systemd{Runner: runner},
		Trash:     fnos.Trash{Layout: layout},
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
