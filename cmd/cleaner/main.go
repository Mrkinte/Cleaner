// cleaner 是飞牛 fnOS 的应用卸载残留清理工具。
//
//	cleaner scan    一次性扫描并输出报告
//	cleaner serve   启动 Web 服务
//	cleaner helper  以 root 运行特权执行器
//
// 飞牛的应用目录与回收站存在大量 0700 / 000 权限目录，权威清单需要读取 PostgreSQL，
// 因此扫描与清理由 root 的 helper 执行；serve 以包用户运行，通过本地 Socket 调用 helper。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mrkinte/cleaner/internal/app"
	"github.com/mrkinte/cleaner/internal/buglist"
	"github.com/mrkinte/cleaner/internal/config"
	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/httpapi"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/privsep"
	"github.com/mrkinte/cleaner/internal/quarantine"
	"github.com/mrkinte/cleaner/internal/scan"
	"github.com/mrkinte/cleaner/internal/scheduler"
	"github.com/mrkinte/cleaner/internal/store"
	"github.com/mrkinte/cleaner/internal/task"
	"github.com/mrkinte/cleaner/internal/update"
	"github.com/mrkinte/cleaner/web"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "scan":
		err = runScan(os.Args[2:])
	case "clean":
		err = runClean(os.Args[2:])
	case "quarantine":
		err = runQuarantine(os.Args[2:])
	case "trash":
		err = runTrash(os.Args[2:])
	case "docker":
		err = runDocker(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "helper":
		err = runHelper(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `cleaner %s — 飞牛应用卸载残留清理工具

用法:
  cleaner scan       [--json] [--config PATH] [--data-dir PATH] [--quiet]
  cleaner clean      [--dry-run] [--yes] [--include-review] [--app NAME]
  cleaner quarantine list
  cleaner quarantine restore <批次ID>
  cleaner quarantine purge   <批次ID>
  cleaner trash      purge [--days N] [--yes]
  cleaner docker     prune [--yes]
  cleaner serve      [--listen ADDR] [--socket PATH --base-path PREFIX --gateway] [--helper PATH] [--config PATH]
  cleaner helper     --socket PATH [--user NAME] [--config PATH]
  cleaner version

说明:
  清理不是删除，而是移入隔离区（原子 rename），可用 restore 还原。
  clean 默认只预览，必须显式加 --yes 才执行。
  serve 以包用户运行时需通过 --helper 连接以 root 运行的特权执行器。
  扫描与清理需要 root 权限，非 root 运行时部分信息会缺失。
`, version)
}

func runScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件路径，默认使用内置配置")
	dataDir := fs.String("data-dir", "", "覆盖数据目录")
	asJSON := fs.Bool("json", false, "以 JSON 输出完整报告")
	quiet := fs.Bool("quiet", false, "不输出进度")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}

	scanner := app.NewScanner(config.NewHolder(cfg))
	report, err := scanner.Run(context.Background(), func(p scan.Progress) {
		if !*quiet {
			fmt.Fprintf(os.Stderr, "[%3d%%] %s\n", p.Percent, p.Message)
		}
	})
	if err != nil {
		return err
	}

	if st, serr := store.New(cfg.ScansDir()); serr == nil {
		if serr := st.Save(report); serr != nil {
			fmt.Fprintln(os.Stderr, "警告: 保存扫描结果失败:", serr)
		}
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}

	printSummary(report)
	return nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件路径")
	listen := fs.String("listen", "", "监听地址，仅调试用，例如 127.0.0.1:9090")
	socket := fs.String("socket", "", "监听 Unix Socket 路径，供飞牛统一网关转发")
	basePath := fs.String("base-path", "", "URL 前缀，例如 /app/cleaner")
	gateway := fs.Bool("gateway", false, "启用飞牛网关鉴权，仅允许管理员访问")
	helperSocket := fs.String("helper", "", "特权执行器 Socket 路径，为空时在进程内执行")
	_ = fs.Parse(args)

	if *socket != "" && *listen != "" {
		return fmt.Errorf("-socket 与 -listen 不能同时使用")
	}
	if *gateway && *socket == "" {
		return fmt.Errorf("-gateway 需要配合 -socket 使用，避免端口被绕过")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *listen != "" {
		cfg.Listen = *listen
	}

	st, err := store.New(cfg.ScansDir())
	if err != nil {
		return err
	}

	if *cfgPath == "" {
		*cfgPath = cfg.DefaultPath()
	}
	holder := config.NewHolder(cfg)

	engine, err := newEngine(*helperSocket, cfg.DataDir)
	if err != nil {
		return err
	}
	if *helperSocket != "" {
		pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if _, err := engine.System(pingCtx); err != nil {
			fmt.Fprintln(os.Stderr, "警告: 特权执行器不可用:", err)
		}
		cancel()
	}

	srv := &httpapi.Server{
		Config:      holder,
		ConfigPath:  *cfgPath,
		Engine:      engine,
		Store:       st,
		Tasks:       task.NewManager(),
		Assets:      web.FS(),
		Quarantine:  app.NewManagedQuarantine(holder, engine),
		Version:     version,
		Update:      update.New(version),
		Bugs:        buglist.New(),
		BasePath:    *basePath,
		GatewayAuth: *gateway,
	}

	manager := srv.Quarantine

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sch := &scheduler.Scheduler{}
	sch.Jobs = append(sch.Jobs, scheduler.Job{
		Name:     "隔离区过期释放",
		Interval: time.Hour,
		Run: func(ctx context.Context) {
			ids, err := manager.Expire(ctx, time.Now())
			if err != nil {
				log.Printf("隔离区过期释放失败: %v", err)
				return
			}
			if len(ids) > 0 {
				log.Printf("已释放过期隔离批次: %v", ids)
			}
		},
	})
	sch.Jobs = append(sch.Jobs, scheduler.Job{
		Name:     "回收站自动清理",
		Interval: 24 * time.Hour,
		Run: func(ctx context.Context) {
			current := holder.Get()
			if !current.TrashAutoPurge {
				return
			}
			result, err := engine.TrashPurgeExpired(ctx, current.TrashRetentionDays, false, time.Now())
			if err != nil {
				log.Printf("回收站清理失败: %v", err)
				return
			}
			log.Printf("回收站清理完成: %d 项, %s", result.Removed, humanBytes(result.Bytes))
		},
	})
	go sch.Start(ctx)

	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// 收到终止信号后停止接收新请求，并等待在途请求结束。
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	if *helperSocket == "" && os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "警告: 未配置 -helper 且当前非 root 运行，特权操作将失败")
	}

	if *socket != "" {
		if err := os.Remove(*socket); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("清理旧 Socket 失败: %w", err)
		}
		listener, err := net.Listen("unix", *socket)
		if err != nil {
			return fmt.Errorf("监听 Unix Socket 失败: %w", err)
		}
		defer func() { _ = os.Remove(*socket) }()
		if err := os.Chmod(*socket, 0o660); err != nil {
			return fmt.Errorf("设置 Socket 权限失败: %w", err)
		}
		fmt.Fprintf(os.Stderr, "cleaner 已启动: unix %s（前缀 %s）\n", *socket, srv.BasePath)
		return ignoreServerClosed(httpServer.Serve(listener))
	}

	fmt.Fprintf(os.Stderr, "cleaner 已启动: http://%s\n", cfg.Listen)
	return ignoreServerClosed(httpServer.ListenAndServe())
}

// ignoreServerClosed 把优雅退出视为正常结束。
func ignoreServerClosed(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// newEngine 在配置 helper Socket 时返回 Socket 客户端，否则返回本地实现。
func newEngine(helperSocket, dataDir string) (privsep.Engine, error) {
	if helperSocket != "" {
		return privsep.NewClient(helperSocket), nil
	}
	return app.NewService(dataDir)
}

// runHelper 启动特权执行器，由 root 运行，只接受本地 Socket 调用。
func runHelper(args []string) error {
	fs := flag.NewFlagSet("helper", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件路径")
	socket := fs.String("socket", "", "监听 Unix Socket 路径")
	username := fs.String("user", "", "允许连接的用户名，默认为不校验")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	service, err := app.NewService(cfg.DataDir)
	if err != nil {
		return err
	}
	defer service.Close()
	allowedUID, err := privsep.LookupUID(*username)
	if err != nil {
		return fmt.Errorf("解析用户失败: %w", err)
	}

	listener, err := privsep.Listen(*socket, *username)
	if err != nil {
		return err
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(*socket)
	}()

	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "警告: helper 未以 root 运行，特权操作可能失败")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(os.Stderr, "cleaner helper 已启动: unix %s\n", *socket)
	return (&privsep.Server{Engine: service, AllowedUID: allowedUID}).Serve(ctx, listener)
}

// runClean 扫描后把符合条件的残留移入隔离区。
// 默认只预览，必须显式 --yes 才会真正移动文件。
func runClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件路径")
	dataDir := fs.String("data-dir", "", "覆盖数据目录")
	dryRun := fs.Bool("dry-run", false, "只预览，不移动任何文件")
	yes := fs.Bool("yes", false, "确认执行")
	includeReview := fs.Bool("include-review", false, "同时处理需要人工确认的条目")
	appName := fs.String("app", "", "只处理指定应用名")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}

	manager, err := app.NewQuarantine(config.NewHolder(cfg))
	if err != nil {
		return err
	}
	st, err := store.New(cfg.ScansDir())
	if err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "正在扫描…")
	report, err := app.NewScanner(config.NewHolder(cfg)).Run(context.Background(), nil)
	if err != nil {
		return err
	}
	if err := st.Save(report); err != nil {
		fmt.Fprintln(os.Stderr, "警告: 保存扫描结果失败:", err)
	}

	targets := selectTargets(report, *includeReview, *appName)
	if len(targets) == 0 {
		fmt.Println("没有符合条件的条目")
		return nil
	}

	batch, problems, err := manager.Plan(context.Background(), targets)
	if err != nil {
		return err
	}
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "跳过 %s: %s\n", p.Path, p.Reason)
	}
	if len(batch.Entries) == 0 {
		fmt.Println("没有可执行的条目")
		return nil
	}

	fmt.Println()
	fmt.Printf("批次 %s，共 %d 项，合计 %s\n", batch.ID, len(batch.Entries), humanBytes(sumSize(batch.Entries)))
	printEntries(batch)

	if *dryRun || !*yes {
		fmt.Println("\n以上为预览，未改动任何文件。加 --yes 执行。")
		return nil
	}

	if err := manager.Execute(context.Background(), batch); err != nil {
		return err
	}

	fmt.Println()
	printEntries(batch)
	fmt.Printf("\n保留至 %s，可随时还原:\n  sudo cleaner quarantine restore %s\n",
		batch.ExpiresAt.Format("2006-01-02 15:04"), batch.ID)
	return nil
}

func runQuarantine(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法: cleaner quarantine list|restore|purge [批次ID]")
	}
	sub, rest := args[0], args[1:]

	flags := flag.NewFlagSet("quarantine "+sub, flag.ExitOnError)
	cfgPath := flags.String("config", "", "配置文件路径")
	dataDir := flags.String("data-dir", "", "覆盖数据目录")
	_ = flags.Parse(rest)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}

	manager, err := app.NewQuarantine(config.NewHolder(cfg))
	if err != nil {
		return err
	}

	switch sub {
	case "list":
		batches, lerr := manager.List()
		if lerr != nil {
			return lerr
		}
		if len(batches) == 0 {
			fmt.Println("隔离区为空")
			return nil
		}
		for _, b := range batches {
			fmt.Printf("%-22s %-9s %3d 项  %-10s 保留至 %s\n",
				b.ID, b.Status, len(b.Entries), humanBytes(b.MovableBytes()),
				b.ExpiresAt.Format("2006-01-02"))
		}
		return nil

	case "restore", "purge":
		id := flags.Arg(0)
		if id == "" {
			return fmt.Errorf("缺少批次 ID")
		}
		var batch *quarantine.Batch
		if sub == "restore" {
			batch, err = manager.Restore(context.Background(), id)
		} else {
			batch, err = manager.Purge(context.Background(), id)
		}
		if err != nil {
			return err
		}
		printEntries(batch)
		fmt.Printf("\n批次 %s 状态: %s\n", batch.ID, batch.Status)
		return nil

	default:
		return fmt.Errorf("未知子命令: %s", sub)
	}
}

func selectTargets(r *model.Report, includeReview bool, appName string) []quarantine.Target {
	var targets []quarantine.Target
	for _, item := range r.Items {
		if item.Risk == model.RiskForbidden {
			continue
		}
		if item.Risk == model.RiskReview && !includeReview {
			continue
		}
		if appName != "" && item.AppName != appName {
			continue
		}
		targets = append(targets, quarantine.Target{
			Path:      item.Path,
			AppName:   item.AppName,
			Category:  item.Category,
			Volume:    item.Volume,
			SizeBytes: item.SizeBytes,
		})
	}
	return targets
}

func printEntries(batch *quarantine.Batch) {
	for _, e := range batch.Entries {
		line := fmt.Sprintf("  [%-8s] %-10s %s", e.Status, humanBytes(e.SizeBytes), e.OriginalPath)
		if e.Error != "" {
			line += "  (" + e.Error + ")"
		}
		fmt.Println(line)
	}
}

func sumSize(entries []quarantine.Entry) int64 {
	var total int64
	for _, e := range entries {
		total += e.SizeBytes
	}
	return total
}

// runTrash 按天数清理回收站。默认只预览。
func runTrash(args []string) error {
	if len(args) == 0 || args[0] != "purge" {
		return fmt.Errorf("用法: cleaner trash purge [--days N] [--yes]")
	}

	flags := flag.NewFlagSet("trash purge", flag.ExitOnError)
	cfgPath := flags.String("config", "", "配置文件路径")
	dataDir := flags.String("data-dir", "", "覆盖数据目录")
	days := flags.Int("days", 0, "保留天数，默认取配置值")
	yes := flags.Bool("yes", false, "确认执行")
	_ = flags.Parse(args[1:])

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if *days <= 0 {
		*days = cfg.TrashRetentionDays
	}

	trash := fnos.Trash{Layout: fnos.NewLayout()}
	result, err := trash.PurgeOlderThan(context.Background(), *days, !*yes, time.Now())
	if err != nil {
		return err
	}

	fmt.Printf("保留 %d 天，命中 %d 项，合计 %s\n", result.RetentionDay, result.Removed, humanBytes(result.Bytes))
	if result.Failed > 0 {
		fmt.Printf("失败 %d 项\n", result.Failed)
		for _, p := range result.FailedPaths {
			fmt.Println("  ", p)
		}
	}
	if !*yes {
		fmt.Println("\n以上为预览，未删除任何文件。加 --yes 执行。")
	}
	return nil
}

// runDocker 清理容器与镜像。数据卷不在范围内。默认只预览。
func runDocker(args []string) error {
	if len(args) == 0 || args[0] != "prune" {
		return fmt.Errorf("用法: cleaner docker prune [--yes]")
	}

	flags := flag.NewFlagSet("docker prune", flag.ExitOnError)
	yes := flags.Bool("yes", false, "确认执行")
	_ = flags.Parse(args[1:])

	client := app.NewDocker()
	ctx := context.Background()

	snapshot, err := client.Inspect(ctx)
	if err != nil {
		return err
	}
	containers, images := scan.SplitCleanable(snapshot)
	if len(containers)+len(images) == 0 {
		fmt.Println("没有可清理的容器或镜像")
		return nil
	}

	fmt.Printf("可清理容器 %d 个，镜像 %d 个\n", len(containers), len(images))
	result, err := client.Prune(ctx, containers, images, !*yes)
	if err != nil {
		return err
	}

	fmt.Printf("处理 %d 项，失败 %d 项\n", result.Removed, result.Failed)
	for _, item := range result.FailedItems {
		fmt.Println("  失败:", item)
	}
	if !*yes {
		fmt.Println("\n以上为预览，未删除任何资源。加 --yes 执行。")
	}
	return nil
}

func printSummary(r *model.Report) {
	fmt.Printf("报告 ID   : %s\n", r.ID)
	fmt.Printf("存储空间  : %v\n", r.Volumes)
	fmt.Printf("已安装应用: %d 个\n", len(r.Installed))
	for _, a := range r.Installed {
		fmt.Printf("  - %-24s %-10s %s\n", a.Name, a.Version, a.Status)
	}

	fmt.Printf("\n扫描条目  : %d 个（候选残留 %d 个，合计 %s）\n",
		len(r.Items), r.Stats.ResidualCount, humanBytes(r.Stats.ResidualBytes))
	for _, it := range r.Items {
		fmt.Printf("  [%-9s] %-10s %-34s %s\n",
			it.Risk, humanBytes(it.SizeBytes), it.Path, joinReasons(it.Reasons))
	}

	fmt.Printf("\n回收站    : %d 项，合计 %s\n", r.Stats.TrashCount, humanBytes(r.Stats.TrashBytes))
	for _, t := range r.Trash {
		fmt.Printf("  %-10s %-14s %s\n", humanBytes(t.SizeBytes), t.Volume+"/"+t.UserID, t.OriginalPath)
	}

	if len(r.Warnings) > 0 {
		fmt.Println("\n告警:")
		for _, w := range r.Warnings {
			fmt.Println("  -", w)
		}
	}
}

func joinReasons(reasons []string) string {
	out := ""
	for i, s := range reasons {
		if i > 0 {
			out += "; "
		}
		out += s
	}
	return out
}

func humanBytes(v int64) string {
	const unit = 1024
	if v < unit {
		return fmt.Sprintf("%d B", v)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	f := float64(v)
	i := -1
	for f >= unit && i < len(units)-1 {
		f /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
