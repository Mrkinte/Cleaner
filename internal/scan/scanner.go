// Package scan 负责把飞牛适配层采集到的原始事实，收敛成一份可解释的扫描报告。
package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

// Progress 是一次进度上报。
type Progress struct {
	Stage   string
	Percent int
	Message string
}

// Reporter 接收进度回调，允许为 nil。
type Reporter func(Progress)

// Scanner 是一次扫描的编排器，只依赖 fnos 适配器。
type Scanner struct {
	Layout      fnos.Layout
	Sources     []fnos.InstalledSource
	Process     fnos.Process
	Docker      fnos.Docker
	Systemd     fnos.Systemd
	Trash       fnos.Trash
	Accounts    fnos.Accounts
	Whitelist   func() map[string]struct{}
	SizeWorkers int
}

// whitelist 返回当前白名单，允许配置在运行期被替换。
func (s *Scanner) whitelist() map[string]struct{} {
	if s.Whitelist == nil {
		return nil
	}
	return s.Whitelist()
}

// LoadInstalled 依次尝试各个权威来源，返回第一个成功的结果。
func (s *Scanner) LoadInstalled(ctx context.Context) ([]model.InstalledApp, string, error) {
	if len(s.Sources) == 0 {
		return nil, "", errors.New("未配置任何权威清单来源")
	}
	var errs []string
	for _, src := range s.Sources {
		apps, err := src.List(ctx)
		if err == nil {
			return apps, src.Name(), nil
		}
		errs = append(errs, src.Name()+": "+err.Error())
	}
	return nil, "", errors.New(strings.Join(errs, "; "))
}

// Run 执行一次完整扫描。
func (s *Scanner) Run(ctx context.Context, report Reporter) (*model.Report, error) {
	if report == nil {
		report = func(Progress) {}
	}

	started := time.Now()
	rep := &model.Report{
		ID:        started.Format("20060102-150405"),
		StartedAt: started,
		Volumes:   s.Layout.Volumes,
		Installed: []model.InstalledApp{},
		Items:     []model.Item{},
		Users:     []model.AppUser{},
		Docker:    []model.DockerResource{},
		Trash:     []model.TrashEntry{},
		Warnings:  []string{},
	}

	// 1. 读取权威清单。
	report(Progress{Stage: "installed", Percent: 5, Message: "读取应用中心已安装清单"})
	apps, source, err := s.LoadInstalled(ctx)
	authorityOK := err == nil
	if authorityOK {
		report(Progress{
			Stage:   "installed",
			Percent: 10,
			Message: "权威清单来自 " + source + "，共 " + strconv.Itoa(len(apps)) + " 个应用",
		})
	} else {
		rep.Warnings = append(rep.Warnings, "无法获取权威清单，所有条目降级为人工确认: "+err.Error())
	}
	rep.Installed = apps

	installed := make(map[string]struct{}, len(apps))
	for _, a := range apps {
		installed[a.Name] = struct{}{}
	}

	// 2. 采集系统侧在用迹象。
	report(Progress{Stage: "system", Percent: 15, Message: "采集端口占用与 systemd 单元"})
	holders, herr := s.Process.PortHolders(ctx)
	if herr != nil {
		rep.Warnings = append(rep.Warnings, "端口采集失败: "+herr.Error())
		holders = map[int][]int{}
	}
	units := s.Systemd.Units(ctx)

	report(Progress{Stage: "docker", Percent: 22, Message: "采集 Docker 资源"})
	snapshot, derr := s.Docker.Inspect(ctx)
	if derr != nil {
		rep.Warnings = append(rep.Warnings, "Docker 采集失败: "+derr.Error())
	}
	rep.Docker = buildDockerResources(snapshot)
	dockerNames := make(map[string]struct{}, len(snapshot.Containers))
	for _, container := range snapshot.Containers {
		dockerNames[strings.ToLower(container.Name)] = struct{}{}
	}

	// 3. 枚举受管目录。
	roots := s.Layout.ManagedRoots()
	var items []model.Item

	for i, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		percent := 25
		if len(roots) > 0 {
			percent = 25 + 45*(i+1)/len(roots)
		}
		report(Progress{Stage: "enumerate", Percent: percent, Message: "枚举 " + root.Path})

		entries, rerr := os.ReadDir(root.Path)
		if rerr != nil {
			rep.Warnings = append(rep.Warnings, "无法读取 "+root.Path+": "+rerr.Error())
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), "@") {
				continue
			}
			items = append(items, model.Item{
				Path:     filepath.Join(root.Path, e.Name()),
				AppName:  e.Name(),
				Category: root.Category,
				Scope:    root.Scope,
				Volume:   root.Volume,
			})
		}
	}

	// 4. 逐条判定。
	report(Progress{Stage: "classify", Percent: 72, Message: "判定风险等级"})
	for i := range items {
		it := &items[i]

		pid := s.Process.ReadPidFile(s.pidFile(it.AppName))
		alive := s.Process.Alive(pid)

		ev := Evidence{
			Installed:   has(installed, it.AppName),
			Whitelisted: has(s.whitelist(), it.AppName),
			Pid:         pid,
			PidAlive:    alive,
			Ports:       holders[pid],
			SystemdUnit: fnos.MatchUnit(units, it.AppName),
		}
		if _, ok := dockerNames[strings.ToLower(it.AppName)]; ok {
			ev.DockerContainer = it.AppName
		}

		if !authorityOK {
			it.Risk = model.RiskForbidden
			it.Reasons = []string{"权威清单不可用，禁止自动判定"}
			continue
		}
		it.Risk, it.Reasons = Classify(ev)
	}

	// 5. 统计占用。
	report(Progress{Stage: "size", Percent: 78, Message: "统计目录占用"})
	s.fillSizes(items)

	// 6. 回收站。
	report(Progress{Stage: "trash", Percent: 88, Message: "扫描回收站"})
	for _, b := range s.Trash.Buckets() {
		rep.Trash = append(rep.Trash, s.Trash.Entries(b, true)...)
	}

	// 7. 残留应用用户。
	report(Progress{Stage: "users", Percent: 92, Message: "检查残留应用用户"})
	users, userWarnings := s.collectAppUsers(ctx, apps, authorityOK, installed, items)
	rep.Users = users
	rep.Warnings = append(rep.Warnings, userWarnings...)

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Risk != items[j].Risk {
			return riskOrder(items[i].Risk) < riskOrder(items[j].Risk)
		}
		return items[i].SizeBytes > items[j].SizeBytes
	})
	rep.Items = items

	for _, it := range items {
		if it.Risk == model.RiskForbidden {
			continue
		}
		rep.Stats.ResidualCount++
		rep.Stats.ResidualBytes += it.SizeBytes
	}
	for _, t := range rep.Trash {
		rep.Stats.TrashCount++
		rep.Stats.TrashBytes += t.SizeBytes
	}
	for _, resource := range rep.Docker {
		if resource.Risk == model.RiskForbidden {
			continue
		}
		rep.Stats.DockerCount++
		rep.Stats.DockerBytes += resource.SizeBytes
	}

	rep.FinishedAt = time.Now()
	report(Progress{Stage: "done", Percent: 100, Message: "扫描完成"})
	return rep, nil
}

// pidFile 依次尝试常见位置，找到第一个存在的 app.pid。
func (s *Scanner) pidFile(app string) string {
	candidates := make([]string, 0, len(s.Layout.Volumes)+2)
	for _, v := range s.Layout.Volumes {
		candidates = append(candidates, filepath.Join(v, fnos.DirAppData, app, "app.pid"))
	}
	candidates = append(candidates,
		filepath.Join(fnos.OfficialRoot, fnos.DirAppData, app, "app.pid"),
		filepath.Join(fnos.RuntimeRoot, app, "app.pid"),
	)
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// fillSizes 并发统计目录占用，避免大目录串行拖慢整体扫描。
func (s *Scanner) fillSizes(items []model.Item) {
	workers := s.SizeWorkers
	if workers <= 0 {
		workers = 4
	}
	if workers > len(items) {
		workers = len(items)
	}
	if workers == 0 {
		return
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				items[i].SizeBytes = platform.DirSize(items[i].Path)
				items[i].Owner = platform.Owner(items[i].Path)
				if info, err := os.Lstat(items[i].Path); err == nil {
					items[i].ModTime = info.ModTime()
				}
			}
		}()
	}
	for i := range items {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

func has(set map[string]struct{}, key string) bool {
	if set == nil {
		return false
	}
	_, ok := set[key]
	return ok
}

// collectAppUsers 合并用户证据与残留目录归属，生成应用用户条目。
func (s *Scanner) collectAppUsers(
	ctx context.Context,
	apps []model.InstalledApp,
	authorityOK bool,
	installed map[string]struct{},
	items []model.Item,
) ([]model.AppUser, []string) {
	evidences, warnings := s.Accounts.Collect(ctx, apps)
	if len(evidences) == 0 {
		return []model.AppUser{}, warnings
	}

	owners := make(map[string][]model.Item)
	for _, item := range items {
		if item.Owner == "" {
			continue
		}
		owners[item.Owner] = append(owners[item.Owner], item)
	}
	whitelist := s.whitelist()

	users := make([]model.AppUser, 0, len(evidences))
	for _, ev := range evidences {
		for _, item := range owners[ev.Username] {
			ev.OwnedPaths = append(ev.OwnedPaths, item.Path)
			if ev.AppName == "" {
				ev.AppName = item.AppName
			}
			if has(whitelist, item.AppName) {
				ev.Whitelisted = true
			}
		}
		if has(whitelist, ev.Username) {
			ev.Whitelisted = true
		}
		if has(installed, ev.Username) {
			ev.Protected = true
		}

		var risk model.Risk
		var reasons []string
		if !authorityOK {
			risk = model.RiskForbidden
			reasons = []string{"权威清单不可用，禁止自动判定"}
		} else {
			risk, reasons = ClassifyAppUser(ev)
		}
		if ev.Groups == nil {
			ev.Groups = []string{}
		}
		users = append(users, model.AppUser{
			Username:  ev.Username,
			UID:       ev.UID,
			Groups:    ev.Groups,
			Groupname: ev.Groupname,
			Home:      ev.Home,
			Shell:     ev.Shell,
			AppName:   ev.AppName,
			Risk:      risk,
			Reasons:   reasons,
		})
	}

	sort.SliceStable(users, func(i, j int) bool {
		if users[i].Risk != users[j].Risk {
			return riskOrder(users[i].Risk) < riskOrder(users[j].Risk)
		}
		return users[i].Username < users[j].Username
	})
	return users, warnings
}

func riskOrder(r model.Risk) int {
	switch r {
	case model.RiskReview:
		return 0
	case model.RiskSafe:
		return 1
	default:
		return 2
	}
}
