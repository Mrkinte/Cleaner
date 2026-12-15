package fnos

import (
	"context"
	"strings"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

// InstalledSource 提供应用中心当前已安装应用的权威清单。
type InstalledSource interface {
	Name() string
	List(ctx context.Context) ([]model.InstalledApp, error)
}

// PostgresSource 直接查询飞牛应用中心的 PostgreSQL 库。
type PostgresSource struct {
	Runner platform.Runner
}

func (s PostgresSource) Name() string { return "postgres" }

func (s PostgresSource) List(ctx context.Context) ([]model.InstalledApp, error) {
	const query = `select app_name, coalesce(name,''), coalesce(version,''), coalesce(status,'') from app order by app_name`
	out, err := s.Runner.Run(ctx, "psql",
		"-U", "postgres",
		"-d", "appcenter",
		"-At", "-F", "\t",
		"-c", query,
	)
	if err != nil {
		return nil, err
	}
	return parseAppRows(out), nil
}

func parseAppRows(out string) []model.InstalledApp {
	var apps []model.InstalledApp
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) == 0 || f[0] == "" {
			continue
		}
		app := model.InstalledApp{Name: f[0], Source: "postgres"}
		if len(f) > 1 {
			app.Display = f[1]
		}
		if len(f) > 2 {
			app.Version = f[2]
		}
		if len(f) > 3 {
			app.Status = f[3]
		}
		apps = append(apps, app)
	}
	return apps
}

// CLISource 解析 appcenter-cli 的表格输出，作为 PostgreSQL 不可用时的降级方案。
type CLISource struct {
	Runner platform.Runner
	Path   string
}

func (s CLISource) Name() string { return "appcenter-cli" }

func (s CLISource) List(ctx context.Context) ([]model.InstalledApp, error) {
	path := s.Path
	if path == "" {
		path = "/usr/trim/bin/appcenter-cli"
	}
	out, err := s.Runner.Run(ctx, path, "list")
	if err != nil {
		return nil, err
	}
	return parseCLITable(out), nil
}

// parseCLITable 解析如下形式：
//
//	│ atlas-fnos       │ Atlas        │ 1.5.0   │ running │                 │
func parseCLITable(out string) []model.InstalledApp {
	var apps []model.InstalledApp
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "│") {
			continue
		}
		if strings.ContainsAny(line, "─┼") {
			continue
		}
		parts := strings.Split(line, "│")
		if len(parts) < 3 {
			continue
		}
		fields := make([]string, 0, len(parts)-2)
		for _, p := range parts[1 : len(parts)-1] {
			fields = append(fields, strings.TrimSpace(p))
		}
		if len(fields) == 0 || fields[0] == "" {
			continue
		}
		if strings.EqualFold(fields[0], "APP NAME") {
			continue
		}
		app := model.InstalledApp{Name: fields[0], Source: "appcenter-cli"}
		if len(fields) > 1 {
			app.Display = fields[1]
		}
		if len(fields) > 2 {
			app.Version = fields[2]
		}
		if len(fields) > 3 {
			app.Status = fields[3]
		}
		apps = append(apps, app)
	}
	return apps
}
