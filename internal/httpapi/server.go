// Package httpapi 提供面向浏览器的 HTTP 接口与前端静态资源托管。
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrkinte/cleaner/internal/buglist"
	"github.com/mrkinte/cleaner/internal/config"
	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/privsep"
	"github.com/mrkinte/cleaner/internal/quarantine"
	"github.com/mrkinte/cleaner/internal/scan"
	"github.com/mrkinte/cleaner/internal/store"
	"github.com/mrkinte/cleaner/internal/task"
	"github.com/mrkinte/cleaner/internal/update"
)

// hexColorPattern 是主题色的合法格式。
var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Server 聚合 HTTP 层所需依赖。特权操作一律经由 Engine 执行。
type Server struct {
	Config      *config.Holder
	ConfigPath  string
	Engine      privsep.Engine
	Store       store.Store
	Tasks       *task.Manager
	Assets      fs.FS
	Quarantine  *quarantine.Manager
	Update      *update.Service
	Bugs        *buglist.Service
	Version     string
	BasePath    string
	GatewayAuth bool

	junkMu     sync.RWMutex
	junkReport *model.JunkReport

	targetedMu     sync.RWMutex
	targetedReport *model.TargetedReport
	targetedOpMu   sync.Mutex
}

func (s *Server) cfg() config.Config {
	return s.Config.Get()
}

// Handler 构建路由表。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("GET /api/bugs", s.handleBugs)
	mux.HandleFunc("GET /api/system", s.handleSystem)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("PUT /api/config", s.handleConfigUpdate)
	mux.HandleFunc("GET /api/apps", s.handleApps)
	mux.HandleFunc("GET /api/scans", s.handleScanList)
	mux.HandleFunc("POST /api/scan", s.handleScanStart)
	mux.HandleFunc("GET /api/scans/{id}", s.handleScanGet)
	mux.HandleFunc("GET /api/scans/{id}/events", s.handleScanEvents)
	mux.HandleFunc("POST /api/cleanup", s.handleCleanup)
	mux.HandleFunc("GET /api/trash/entries", s.handleTrashEntries)
	mux.HandleFunc("POST /api/trash/purge", s.handleTrashPurge)
	mux.HandleFunc("POST /api/docker/prune", s.handleDockerPrune)
	mux.HandleFunc("POST /api/junk/scan", s.handleJunkScan)
	mux.HandleFunc("GET /api/junk", s.handleJunkGet)
	mux.HandleFunc("POST /api/junk/delete", s.handleJunkDelete)
	mux.HandleFunc("POST /api/users/delete", s.handleUsersDelete)
	mux.HandleFunc("POST /api/disk/scan", s.handleDiskScan)
	mux.HandleFunc("POST /api/disk/scan/{id}/cancel", s.handleDiskCancel)
	mux.HandleFunc("GET /api/disk/window", s.handleDiskWindow)
	mux.HandleFunc("GET /api/disk/overview", s.handleDiskOverview)
	mux.HandleFunc("GET /api/disk/status", s.handleDiskStatus)
	mux.HandleFunc("GET /api/disk/children", s.handleDiskChildren)
	mux.HandleFunc("GET /api/disk/types", s.handleDiskTypes)
	mux.HandleFunc("GET /api/disk/type-files", s.handleDiskTypeFiles)
	mux.HandleFunc("GET /api/disk/categories", s.handleDiskCategories)
	mux.HandleFunc("PUT /api/disk/categories", s.handleDiskSaveCategories)
	mux.HandleFunc("DELETE /api/disk/data", s.handleDiskClear)
	mux.HandleFunc("POST /api/disk/move-to-trash", s.handleDiskMoveToTrash)
	mux.HandleFunc("POST /api/targeted/scan", s.handleTargetedScan)
	mux.HandleFunc("POST /api/targeted/scan/{id}/cancel", s.handleTargetedCancel)
	mux.HandleFunc("GET /api/targeted", s.handleTargetedGet)
	mux.HandleFunc("GET /api/targeted/entries", s.handleTargetedEntries)
	mux.HandleFunc("POST /api/targeted/move-to-trash", s.handleTargetedMoveToTrash)
	mux.HandleFunc("GET /api/batches", s.handleBatchList)
	mux.HandleFunc("DELETE /api/batches", s.handleBatchClear)
	mux.HandleFunc("GET /api/batches/{id}", s.handleBatchGet)
	mux.HandleFunc("POST /api/batches/{id}/restore", s.handleBatchRestore)
	mux.HandleFunc("POST /api/batches/{id}/purge", s.handleBatchPurge)
	mux.HandleFunc("DELETE /api/batches/{id}", s.handleBatchDelete)
	mux.Handle("/", s.spaHandler())

	var handler http.Handler = mux
	if base := strings.TrimSuffix(s.basePath(), "/"); base != "" {
		handler = withBasePath(base, handler)
	}
	if s.GatewayAuth {
		handler = withGatewayAuth(handler)
	}
	return withHeaders(handler)
}

// basePath 返回带结尾斜杠的前缀，根路径固定为 "/"。
func (s *Server) basePath() string {
	path := strings.TrimSpace(s.BasePath)
	if path == "" || path == "/" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimSuffix(path, "/") + "/"
}

// withBasePath 去掉网关前缀后再交给内部路由，保证路由表仍按根路径编写。
func withBasePath(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == prefix {
			target := prefix + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}

		clone := new(http.Request)
		*clone = *r
		urlCopy := *r.URL
		urlCopy.Path = strings.TrimPrefix(r.URL.Path, prefix)
		urlCopy.RawPath = ""
		clone.URL = &urlCopy
		next.ServeHTTP(w, clone)
	})
}

// withGatewayAuth 校验飞牛统一网关转发的用户 Header，仅放行管理员。
func withGatewayAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.Header.Get("X-Trim-Userid")) == "" {
			writeError(w, http.StatusForbidden, "请通过飞牛网关访问 Cleaner")
			return
		}
		if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Trim-Isadmin")), "true") {
			writeError(w, http.StatusForbidden, "仅管理员可使用 Cleaner")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.Version,
		"time":    time.Now(),
	})
}

// handleUpdateCheck 查询 GitHub 最新 Release；refresh=true 绕过服务端缓存。
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.Update == nil {
		writeError(w, http.StatusServiceUnavailable, "更新检查不可用")
		return
	}

	force := r.URL.Query().Get("refresh") == "true"
	result, err := s.Update.Check(r.Context(), force)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleBugs 返回 GitHub 仓库中的已排期问题清单。
func (s *Server) handleBugs(w http.ResponseWriter, r *http.Request) {
	if s.Bugs == nil {
		writeError(w, http.StatusServiceUnavailable, "BUG 列表不可用")
		return
	}
	writeJSON(w, http.StatusOK, s.Bugs.List(r.Context()))
}

// systemResponse 在特权执行器环境信息上补充 Web 进程自身的运行身份。
type systemResponse struct {
	privsep.SystemInfo
	ServiceUID  int    `json:"serviceUid"`
	ServiceUser string `json:"serviceUser"`
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	info, err := s.Engine.System(ctx)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, systemResponse{
		SystemInfo:  info,
		ServiceUID:  os.Getuid(),
		ServiceUser: serviceUserName(),
	})
}

func serviceUserName() string {
	account, err := user.Current()
	if err != nil {
		return strconv.Itoa(os.Getuid())
	}
	return account.Username
}

func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg())
}

// handleConfigUpdate 持久化可变配置项；监听地址与数据目录不可修改。
func (s *Server) handleConfigUpdate(w http.ResponseWriter, r *http.Request) {
	var incoming config.Config
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	current := s.cfg()
	incoming.Listen = current.Listen
	incoming.DataDir = current.DataDir
	if incoming.TrashRetentionDays <= 0 {
		incoming.TrashRetentionDays = current.TrashRetentionDays
	}
	if incoming.QuarantineDays <= 0 {
		incoming.QuarantineDays = current.QuarantineDays
	}
	if incoming.PrimaryColor != "" && !hexColorPattern.MatchString(incoming.PrimaryColor) {
		incoming.PrimaryColor = current.PrimaryColor
	}

	if err := incoming.Save(s.ConfigPath); err != nil {
		writeError(w, http.StatusInternalServerError, "保存配置失败: "+err.Error())
		return
	}
	s.Config.Set(incoming)
	writeJSON(w, http.StatusOK, incoming)
}

// handleTrashEntries 按需返回回收站目录下的直接子项。
func (s *Server) handleTrashEntries(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "未指定目录路径")
		return
	}
	entries, err := s.Engine.TrashChildren(r.Context(), path)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	if entries == nil {
		entries = []model.TrashEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

type trashPurgeRequest struct {
	Paths  []string `json:"paths"`
	DryRun bool     `json:"dryRun"`
}

// handleTrashPurge 删除指定的回收站条目。
// 保留天数只作用于定时清理，不在此接口生效。
func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	var req trashPurgeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "未指定要删除的条目")
		return
	}

	result, err := s.Engine.TrashPurgePaths(r.Context(), req.Paths, req.DryRun)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	result, err := s.Engine.Installed(ctx)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source": result.Source,
		"apps":   result.Apps,
	})
}

func (s *Server) handleScanList(w http.ResponseWriter, _ *http.Request) {
	metas, err := s.Store.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, metas)
}

func (s *Server) handleScanStart(w http.ResponseWriter, _ *http.Request) {
	snap := s.Tasks.Start("scan", func(ctx context.Context, report func(int, string)) (any, error) {
		rep, err := s.Engine.Scan(ctx, s.cfg().Whitelist, func(p privsep.Progress) {
			report(p.Percent, p.Message)
		})
		if err != nil {
			return nil, err
		}
		if err := s.Store.Save(rep); err != nil {
			return rep, fmt.Errorf("保存扫描结果失败: %w", err)
		}
		return rep, nil
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"taskId": snap.ID})
}

func (s *Server) handleScanGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, ok := s.Tasks.Get(id)
	if !ok {
		if rep, err := s.Store.Load(id); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"id":     id,
				"status": task.Done,
				"result": rep,
			})
			return
		}
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleScanEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ch, cancel, ok := s.Tasks.Subscribe(id)
	if !ok {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	defer cancel()

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "当前连接不支持流式响应")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	enc := json.NewEncoder(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case snap := <-ch:
			if _, err := fmt.Fprint(w, "event: progress\ndata: "); err != nil {
				return
			}
			if err := enc.Encode(snap); err != nil {
				return
			}
			if _, err := fmt.Fprint(w, "\n"); err != nil {
				return
			}
			flusher.Flush()
			if snap.Status != task.Running {
				return
			}
		}
	}
}

type cleanupRequest struct {
	ScanID   string   `json:"scanId"`
	Paths    []string `json:"paths"`
	OnlySafe bool     `json:"onlySafe"`
	DryRun   bool     `json:"dryRun"`
}

// handleCleanup 依据一次扫描结果把选中的条目移入隔离区。
// 默认 dryRun，必须显式传 false 才会真正移动文件。
func (s *Server) handleCleanup(w http.ResponseWriter, r *http.Request) {
	var req cleanupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if req.ScanID == "" {
		writeError(w, http.StatusBadRequest, "缺少 scanId")
		return
	}

	report, err := s.Store.Load(req.ScanID)
	if err != nil {
		writeError(w, http.StatusNotFound, "扫描结果不存在")
		return
	}

	allowed := make(map[string]struct{}, len(req.Paths))
	for _, p := range req.Paths {
		allowed[p] = struct{}{}
	}

	var targets []quarantine.Target
	for _, item := range report.Items {
		if item.Risk == model.RiskForbidden {
			continue
		}
		if req.OnlySafe && item.Risk != model.RiskSafe {
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[item.Path]; !ok {
				continue
			}
		}
		targets = append(targets, quarantine.Target{
			Path:      item.Path,
			AppName:   item.AppName,
			Category:  item.Category,
			Volume:    item.Volume,
			SizeBytes: item.SizeBytes,
		})
	}

	batch, problems, err := s.Quarantine.Plan(r.Context(), targets)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	executed := false

	if !req.DryRun && len(batch.Entries) > 0 {
		if err := s.Quarantine.Execute(r.Context(), batch); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		executed = true
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"batch":    batch,
		"problems": problems,
		"executed": executed,
	})
}

// handleJunkScan 启动一次跨系统垃圾文件扫描，结果保留在内存中供删除校验使用。
func (s *Server) handleJunkScan(w http.ResponseWriter, _ *http.Request) {
	snap := s.Tasks.Start("junk", func(ctx context.Context, report func(int, string)) (any, error) {
		rep, err := s.Engine.JunkScan(ctx, func(p privsep.Progress) {
			report(p.Percent, p.Message)
		})
		if err != nil {
			return nil, err
		}
		s.junkMu.Lock()
		s.junkReport = rep
		s.junkMu.Unlock()
		return rep, nil
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"taskId": snap.ID})
}

func (s *Server) handleJunkGet(w http.ResponseWriter, _ *http.Request) {
	s.junkMu.RLock()
	rep := s.junkReport
	s.junkMu.RUnlock()
	if rep == nil {
		writeError(w, http.StatusNotFound, "尚未扫描跨系统遗留文件")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

type junkDeleteRequest struct {
	Paths   []string `json:"paths"`
	Execute bool     `json:"execute"`
}

// handleJunkDelete 直接删除选中的垃圾文件。
// 请求路径必须与最近一次扫描结果求交集，服务端还会逐条重新校验卷范围与文件名规则。
// execute 不传时按 dryRun 处理，避免误删。
func (s *Server) handleJunkDelete(w http.ResponseWriter, r *http.Request) {
	var req junkDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "未指定要删除的条目")
		return
	}

	s.junkMu.RLock()
	rep := s.junkReport
	s.junkMu.RUnlock()
	if rep == nil {
		writeError(w, http.StatusBadRequest, "请先扫描跨系统遗留文件")
		return
	}

	allowed := make(map[string]struct{}, len(rep.Entries))
	for _, entry := range rep.Entries {
		allowed[entry.Path] = struct{}{}
	}
	paths := make([]string, 0, len(req.Paths))
	rejected := 0
	for _, p := range req.Paths {
		clean := filepath.Clean(p)
		if _, ok := allowed[clean]; !ok {
			rejected++
			continue
		}
		paths = append(paths, clean)
	}
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "没有可删除的条目，请求项均不在最近一次扫描结果中")
		return
	}

	result, err := s.Engine.JunkDelete(r.Context(), paths, !req.Execute)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	// 删除成功后同步收缩内存中的扫描结果。
	if result.Executed && result.Removed > 0 {
		failed := make(map[string]struct{}, len(result.FailedPaths))
		for _, p := range result.FailedPaths {
			failed[p] = struct{}{}
		}
		removed := make(map[string]struct{}, len(paths))
		for _, p := range paths {
			if _, ok := failed[p]; !ok {
				removed[p] = struct{}{}
			}
		}

		s.junkMu.Lock()
		if current := s.junkReport; current != nil {
			s.junkReport = withoutJunkPaths(current, removed)
		}
		s.junkMu.Unlock()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"removed":     result.Removed,
		"bytes":       result.Bytes,
		"failed":      result.Failed,
		"failedPaths": result.FailedPaths,
		"failedItems": result.FailedItems,
		"executed":    result.Executed,
		"rejected":    rejected,
	})
}

type usersDeleteRequest struct {
	ScanID    string   `json:"scanId"`
	Usernames []string `json:"usernames"`
}

// handleUsersDelete 删除最近一次扫描中的残留应用用户。
func (s *Server) handleUsersDelete(w http.ResponseWriter, r *http.Request) {
	var req usersDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if req.ScanID == "" {
		writeError(w, http.StatusBadRequest, "缺少 scanId")
		return
	}
	if len(req.Usernames) == 0 {
		writeError(w, http.StatusBadRequest, "未指定要清理的用户")
		return
	}

	report, err := s.Store.Load(req.ScanID)
	if err != nil {
		writeError(w, http.StatusNotFound, "扫描结果不存在")
		return
	}
	allowed := make(map[string]struct{}, len(report.Users))
	for _, user := range report.Users {
		if user.Risk != model.RiskSafe {
			continue
		}
		allowed[user.Username] = struct{}{}
	}

	seen := make(map[string]struct{}, len(req.Usernames))
	names := make([]string, 0, len(req.Usernames))
	rejected := 0
	for _, raw := range req.Usernames {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		if _, ok := allowed[name]; !ok {
			rejected++
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	if len(names) == 0 {
		writeError(w, http.StatusBadRequest, "没有可清理的用户，仅最近一次扫描中的安全项可清理")
		return
	}

	result, err := s.Engine.DeleteAppUsers(r.Context(), names, s.cfg().Whitelist)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removed":     result.Removed,
		"failed":      result.Failed,
		"failedItems": result.FailedItems,
		"rejected":    rejected,
	})
}

// withoutJunkPaths 返回剔除指定路径后的报告副本，避免与正在编码旧报告的请求产生竞争。
func withoutJunkPaths(rep *model.JunkReport, removed map[string]struct{}) *model.JunkReport {
	next := *rep
	next.Entries = make([]model.JunkEntry, 0, len(rep.Entries))
	var total int64
	for _, entry := range rep.Entries {
		if _, gone := removed[entry.Path]; gone {
			continue
		}
		next.Entries = append(next.Entries, entry)
		total += entry.SizeBytes
	}
	next.TotalCount = len(next.Entries)
	next.TotalBytes = total
	return &next
}

type diskScanRequest struct {
	Root string `json:"root"`
}

// handleDiskScan 启动一次空间分析扫描。root 为空时扫描全部存储空间。
func (s *Server) handleDiskScan(w http.ResponseWriter, r *http.Request) {
	var req diskScanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	snap := s.Tasks.Start("disk", func(ctx context.Context, report func(int, string)) (any, error) {
		return s.Engine.DiskScan(ctx, req.Root, func(p privsep.Progress) {
			report(p.Percent, p.Message)
		})
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"taskId": snap.ID})
}

// handleDiskWindow 从最近一次扫描的目录树中读取指定目录的下钻窗口。
func (s *Server) handleDiskWindow(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}

	node, err := s.Engine.DiskWindow(r.Context(), path, fnos.DiskWindowDepth)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

// handleDiskCancel 取消正在运行的空间分析任务。
func (s *Server) handleDiskCancel(w http.ResponseWriter, r *http.Request) {
	if !s.Tasks.Cancel(r.PathValue("id")) {
		writeError(w, http.StatusConflict, "任务不存在或已结束")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"canceled": true})
}

// handleDiskOverview 返回空间分析持久化数据的概览。
func (s *Server) handleDiskOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := s.Engine.DiskOverview(r.Context())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

// handleDiskStatus 返回空间分析持久化数据的简要状态。
func (s *Server) handleDiskStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.Engine.DiskStatus(r.Context())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleDiskChildren 分页查询目录子项。
func (s *Server) handleDiskChildren(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q := model.DiskChildrenQuery{
		Path: query.Get("path"),
		Sort: query.Get("sort"),
		Desc: query.Get("order") != "asc",
	}
	if raw := query.Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			q.Offset = v
		}
	}
	if raw := query.Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			q.Limit = v
		}
	}
	page, err := s.Engine.DiskChildren(r.Context(), q)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleDiskTypes 统计指定目录范围内各类型文件的体积与数量。
func (s *Server) handleDiskTypes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	report, err := s.Engine.DiskTypes(r.Context(), path)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleDiskTypeFiles 分页查询指定目录范围内某类型的文件。
func (s *Server) handleDiskTypeFiles(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q := model.DiskTypeFilesQuery{
		Path:     strings.TrimSpace(query.Get("path")),
		Category: strings.TrimSpace(query.Get("category")),
	}
	if q.Category == "" {
		writeError(w, http.StatusBadRequest, "缺少 category 参数")
		return
	}
	if raw := query.Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			q.Offset = v
		}
	}
	if raw := query.Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			q.Limit = v
		}
	}
	page, err := s.Engine.DiskTypeFiles(r.Context(), q)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleDiskCategories 返回文件类型分类规则。
func (s *Server) handleDiskCategories(w http.ResponseWriter, r *http.Request) {
	result, err := s.Engine.DiskCategories(r.Context())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type diskMoveToTrashRequest struct {
	Path string `json:"path"`
}

// handleDiskMoveToTrash 将指定目录或文件移至回收站。
func (s *Server) handleDiskMoveToTrash(w http.ResponseWriter, r *http.Request) {
	var req diskMoveToTrashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	result, err := s.Engine.DiskMoveToTrash(r.Context(), req.Path)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleTargetedScan 启动定向清理扫描。
func (s *Server) handleTargetedScan(w http.ResponseWriter, r *http.Request) {
	var query model.TargetedQuery
	if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	snap := s.Tasks.Start("targeted", func(ctx context.Context, report func(int, string)) (any, error) {
		rep, err := s.Engine.TargetedScan(ctx, query, func(p privsep.Progress) {
			report(p.Percent, p.Message)
		})
		if err != nil {
			return nil, err
		}
		s.targetedMu.Lock()
		s.targetedReport = rep
		s.targetedMu.Unlock()
		return rep.Summary(), nil
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"taskId": snap.ID})
}

// handleTargetedCancel 取消定向清理扫描任务。
func (s *Server) handleTargetedCancel(w http.ResponseWriter, r *http.Request) {
	if !s.Tasks.Cancel(r.PathValue("id")) {
		writeError(w, http.StatusConflict, "任务不存在或已结束")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"canceled": true})
}

// handleTargetedGet 返回最近一次扫描摘要。
func (s *Server) handleTargetedGet(w http.ResponseWriter, _ *http.Request) {
	s.targetedMu.RLock()
	defer s.targetedMu.RUnlock()
	if s.targetedReport == nil {
		writeError(w, http.StatusNotFound, "尚未扫描")
		return
	}
	writeJSON(w, http.StatusOK, s.targetedReport.Summary())
}

// handleTargetedEntries 分页返回扫描结果。
func (s *Server) handleTargetedEntries(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	offset := 0
	if raw := query.Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			offset = v
		}
	}
	limit := 100
	if raw := query.Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > 500 {
		limit = 500
	}
	sortKey := query.Get("sort")
	desc := query.Get("order") != "asc"

	s.targetedMu.RLock()
	rep := s.targetedReport
	if rep == nil {
		s.targetedMu.RUnlock()
		writeError(w, http.StatusNotFound, "尚未扫描")
		return
	}
	entries := append([]model.TargetedEntry(nil), rep.Entries...)
	s.targetedMu.RUnlock()

	sortTargetedEntries(entries, sortKey, desc)
	total := len(entries)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	items := entries[offset:end]
	if items == nil {
		items = []model.TargetedEntry{}
	}
	writeJSON(w, http.StatusOK, model.TargetedEntryPage{Items: items, Total: total})
}

func sortTargetedEntries(entries []model.TargetedEntry, key string, desc bool) {
	less := func(a, b model.TargetedEntry) bool {
		switch key {
		case "name":
			if a.Name != b.Name {
				return a.Name < b.Name
			}
		case "modified":
			if !a.ModifiedAt.Equal(b.ModifiedAt) {
				return a.ModifiedAt.Before(b.ModifiedAt)
			}
		case "created":
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
		default:
			if a.SizeBytes != b.SizeBytes {
				return a.SizeBytes < b.SizeBytes
			}
		}
		return a.Path < b.Path
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if desc {
			return less(entries[j], entries[i])
		}
		return less(entries[i], entries[j])
	})
}

type targetedTrashRequest struct {
	Paths []string `json:"paths"`
}

// handleTargetedMoveToTrash 将选中条目移至回收站。
func (s *Server) handleTargetedMoveToTrash(w http.ResponseWriter, r *http.Request) {
	var req targetedTrashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "未指定要移至回收站的条目")
		return
	}
	s.targetedOpMu.Lock()
	defer s.targetedOpMu.Unlock()

	s.targetedMu.RLock()
	rep := s.targetedReport
	var entries []model.TargetedEntry
	if rep != nil {
		entries = append([]model.TargetedEntry(nil), rep.Entries...)
	}
	s.targetedMu.RUnlock()
	if rep == nil {
		writeError(w, http.StatusBadRequest, "请先执行扫描")
		return
	}

	sizes := make(map[string]int64, len(entries))
	for _, entry := range entries {
		sizes[entry.Path] = entry.SizeBytes
	}
	seen := make(map[string]struct{}, len(req.Paths))
	paths := make([]string, 0, len(req.Paths))
	rejected := 0
	for _, raw := range req.Paths {
		clean := filepath.Clean(raw)
		if _, ok := seen[clean]; ok {
			continue
		}
		if _, ok := sizes[clean]; !ok {
			rejected++
			continue
		}
		seen[clean] = struct{}{}
		paths = append(paths, clean)
	}
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "没有可移至回收站的条目，请求项均不在最近一次扫描结果中")
		return
	}

	result, err := s.Engine.TargetedMoveToTrash(r.Context(), paths)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	moved := make(map[string]struct{}, len(result.Moved))
	var movedBytes int64
	for _, path := range result.Moved {
		moved[path] = struct{}{}
		movedBytes += sizes[path]
	}
	if len(moved) > 0 {
		s.targetedMu.Lock()
		if s.targetedReport == rep {
			s.targetedReport = withoutTargetedPaths(rep, moved)
		}
		s.targetedMu.Unlock()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"moved":       len(result.Moved),
		"bytes":       movedBytes,
		"failed":      len(result.Failed),
		"failedItems": result.Failed,
		"rejected":    rejected,
	})
}

// withoutTargetedPaths 返回移除指定路径后的报告副本。
func withoutTargetedPaths(rep *model.TargetedReport, moved map[string]struct{}) *model.TargetedReport {
	next := *rep
	next.Entries = make([]model.TargetedEntry, 0, len(rep.Entries))
	var removedBytes int64
	for _, entry := range rep.Entries {
		if _, ok := moved[entry.Path]; ok {
			removedBytes += entry.SizeBytes
			continue
		}
		next.Entries = append(next.Entries, entry)
	}
	next.TotalCount -= len(moved)
	if next.TotalCount < 0 {
		next.TotalCount = 0
	}
	next.TotalBytes -= removedBytes
	if next.TotalBytes < 0 {
		next.TotalBytes = 0
	}
	return &next
}

// handleDiskSaveCategories 保存文件类型分类规则。
func (s *Server) handleDiskSaveCategories(w http.ResponseWriter, r *http.Request) {
	var payload model.DiskCategories
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if payload.Categories == nil {
		writeError(w, http.StatusBadRequest, "缺少 categories 参数")
		return
	}
	result, err := s.Engine.DiskSaveCategories(r.Context(), payload.Categories)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleDiskClear 清空空间分析持久化数据。
func (s *Server) handleDiskClear(w http.ResponseWriter, r *http.Request) {
	if err := s.Engine.DiskClear(r.Context()); err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cleared": true})
}

type dockerPruneRequest struct {
	Containers []string `json:"containers"`
	Images     []string `json:"images"`
	DryRun     bool     `json:"dryRun"`
}

// handleDockerPrune 删除容器与镜像。请求中的 ID 必须与服务端重新采集的可清理集合
// 求交集，避免用过期快照删除已在运行的容器。
func (s *Server) handleDockerPrune(w http.ResponseWriter, r *http.Request) {
	var req dockerPruneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	snapshot, err := s.Engine.DockerInspect(r.Context())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	allowedContainers, allowedImages := scan.SplitCleanable(snapshot)

	containers := intersect(req.Containers, allowedContainers)
	images := intersect(req.Images, allowedImages)

	rejected := len(req.Containers) - len(containers) + len(req.Images) - len(images)
	if len(containers)+len(images) == 0 {
		writeError(w, http.StatusBadRequest, "没有可删除的资源，请求项均不可清理")
		return
	}

	result, err := s.Engine.DockerPrune(r.Context(), containers, images, req.DryRun)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"result":   result,
		"rejected": rejected,
	})
}

func intersect(requested, allowed []string) []string {
	if len(requested) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(allowed))
	for _, id := range allowed {
		set[id] = struct{}{}
	}
	var out []string
	for _, id := range requested {
		if _, ok := set[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func (s *Server) handleBatchList(w http.ResponseWriter, _ *http.Request) {
	batches, err := s.Quarantine.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if batches == nil {
		batches = []*quarantine.Batch{}
	}
	writeJSON(w, http.StatusOK, batches)
}

func (s *Server) handleBatchGet(w http.ResponseWriter, r *http.Request) {
	batch, err := s.Quarantine.Load(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "批次不存在")
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (s *Server) handleBatchRestore(w http.ResponseWriter, r *http.Request) {
	batch, err := s.Quarantine.Restore(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (s *Server) handleBatchPurge(w http.ResponseWriter, r *http.Request) {
	batch, err := s.Quarantine.Purge(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

// handleBatchDelete 删除已结束批次的记录，不影响隔离负载。
func (s *Server) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Quarantine.DeleteArchive(id); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "批次不存在")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

// handleBatchClear 一键清理所有已结束批次的记录，仍持有隔离负载的批次会被跳过。
func (s *Server) handleBatchClear(w http.ResponseWriter, _ *http.Request) {
	result, err := s.Quarantine.ClearArchives()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// spaHandler 托管嵌入的前端资源，并对未知路径回退到 index.html。
func (s *Server) spaHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Assets == nil {
			http.Error(w, "前端资源尚未构建，请先执行 make web", http.StatusServiceUnavailable)
			return
		}

		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if file, err := s.Assets.Open(name); err == nil {
				defer file.Close()
				if info, ierr := file.Stat(); ierr == nil && !info.IsDir() {
					if strings.HasPrefix(name, "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					}
					serveFile(w, r, name, info, file)
					return
				}
			}
		}

		// index.html 引用带哈希的资源名，必须每次校验，否则升级后会加载到已不存在的资源。
		w.Header().Set("Cache-Control", "no-cache")
		index, err := s.Assets.Open("index.html")
		if err != nil {
			http.Error(w, "index.html 缺失", http.StatusNotFound)
			return
		}
		defer index.Close()
		info, err := index.Stat()
		if err != nil {
			http.Error(w, "index.html 不可读", http.StatusInternalServerError)
			return
		}
		raw, err := io.ReadAll(index)
		if err != nil {
			http.Error(w, "index.html 不可读", http.StatusInternalServerError)
			return
		}
		// 前端需要知道网关前缀：资源相对路径与路由 base 都依赖此处注入。
		base := []byte(s.basePath())
		html := bytes.ReplaceAll(raw, []byte("__APP_BASE_HREF__"), base)
		html = bytes.ReplaceAll(html, []byte("__APP_BASE_PATH__"), base)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", info.ModTime(), bytes.NewReader(html))
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, name string, info fs.FileInfo, file fs.File) {
	seeker, ok := file.(io.ReadSeeker)
	if !ok {
		http.Error(w, "资源不可读", http.StatusInternalServerError)
		return
	}
	if strings.HasSuffix(name, ".html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	http.ServeContent(w, r, name, info.ModTime(), seeker)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// writeEngineError 把特权执行的错误分类映射为 HTTP 状态码。
func writeEngineError(w http.ResponseWriter, err error) {
	switch privsep.ErrorCode(err) {
	case privsep.CodeUnavailable:
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case privsep.CodeInvalid:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
