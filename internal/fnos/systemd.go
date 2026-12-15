package fnos

import (
	"context"
	"os"
	"strings"

	"github.com/mrkinte/cleaner/internal/platform"
)

// Systemd 用于探测某个应用名是否对应一个仍存在的服务单元。
type Systemd struct {
	Runner platform.Runner
}

// Units 返回当前系统上所有服务单元名（含未运行的）。
func (s Systemd) Units(ctx context.Context) map[string]struct{} {
	units := make(map[string]struct{})

	if out, err := s.Runner.Run(ctx, "systemctl",
		"list-units", "--type=service", "--all", "--no-legend", "--no-pager"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) > 0 {
				units[f[0]] = struct{}{}
			}
		}
	}

	if entries, err := os.ReadDir("/etc/systemd/system"); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				units[e.Name()] = struct{}{}
			}
		}
	}

	return units
}

// MatchUnit 在单元集合中查找与 appName 对应的服务。
// 仅做精确匹配，前缀模糊匹配会让 media 这类短名命中无关单元。
func MatchUnit(units map[string]struct{}, appName string) string {
	candidates := []string{
		appName + ".service",
		"trim_" + strings.ReplaceAll(appName, ".", "_") + ".service",
		"trim_" + appName + ".service",
	}
	for _, c := range candidates {
		if _, ok := units[c]; ok {
			return c
		}
	}
	return ""
}
