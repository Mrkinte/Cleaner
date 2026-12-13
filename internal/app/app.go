// Package app 是组装根，把配置翻译成具体的适配器与扫描器实现。
package app

import (
	"time"

	"github.com/marjin/cleaner/internal/config"
	"github.com/marjin/cleaner/internal/fnos"
	"github.com/marjin/cleaner/internal/platform"
	"github.com/marjin/cleaner/internal/quarantine"
	"github.com/marjin/cleaner/internal/scan"
)

// NewScanner 依据配置装配一个扫描器。
func NewScanner(holder *config.Holder) *scan.Scanner {
	runner := platform.NewRunner()
	layout := fnos.NewLayout()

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
		Whitelist: func() map[string]struct{} { return holder.Get().WhitelistSet() },
	}
}

// ManagedRootPaths 返回所有允许执行清理的目录根。
func ManagedRootPaths() []string {
	roots := fnos.NewLayout().ManagedRoots()
	paths := make([]string, 0, len(roots))
	for _, r := range roots {
		paths = append(paths, r.Path)
	}
	return paths
}

// NewQuarantine 依据配置装配隔离区管理器。
func NewQuarantine(holder *config.Holder) (*quarantine.Manager, error) {
	return quarantine.New(holder.Get().DataDir, ManagedRootPaths(), func() time.Duration {
		return time.Duration(holder.Get().QuarantineDays) * 24 * time.Hour
	})
}

// NewDocker 装配 Docker 适配器。
func NewDocker() *fnos.Docker {
	return &fnos.Docker{Runner: platform.NewRunner()}
}
