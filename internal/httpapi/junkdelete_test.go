package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/privsep"
	"github.com/mrkinte/cleaner/internal/quarantine"
)

type junkStubEngine struct {
	paths  []string
	dryRun bool
	result fnos.JunkDeleteResult
}

func (e *junkStubEngine) JunkDelete(_ context.Context, paths []string, dryRun bool) (fnos.JunkDeleteResult, error) {
	e.paths = append([]string(nil), paths...)
	e.dryRun = dryRun
	return e.result, nil
}

func (*junkStubEngine) DeleteAppUsers(context.Context, []string, []string) (fnos.UserDeleteResult, error) {
	return fnos.UserDeleteResult{}, nil
}

func (*junkStubEngine) Plan(context.Context, string, []quarantine.Target) ([]quarantine.Entry, []quarantine.Problem, error) {
	return nil, nil, nil
}

func (*junkStubEngine) Move(context.Context, []quarantine.Entry, func(int, quarantine.Entry) error) error {
	return nil
}

func (*junkStubEngine) Restore(context.Context, []quarantine.Entry, func(int, quarantine.Entry) error) error {
	return nil
}

func (*junkStubEngine) Purge(context.Context, []quarantine.Entry, func(int, quarantine.Entry) error) error {
	return nil
}

func (*junkStubEngine) System(context.Context) (privsep.SystemInfo, error) {
	return privsep.SystemInfo{}, nil
}

func (*junkStubEngine) Installed(context.Context) (privsep.InstalledResult, error) {
	return privsep.InstalledResult{}, nil
}

func (*junkStubEngine) Scan(context.Context, []string, func(privsep.Progress)) (*model.Report, error) {
	return &model.Report{}, nil
}

func (*junkStubEngine) JunkScan(context.Context, func(privsep.Progress)) (*model.JunkReport, error) {
	return &model.JunkReport{}, nil
}

func (*junkStubEngine) DiskScan(context.Context, string, func(privsep.Progress)) (*model.DiskReport, error) {
	return &model.DiskReport{}, nil
}

func (*junkStubEngine) DiskWindow(context.Context, string, int) (model.DiskNode, error) {
	return model.DiskNode{}, nil
}

func (*junkStubEngine) DiskOverview(context.Context) (model.DiskOverview, error) {
	return model.DiskOverview{}, nil
}

func (*junkStubEngine) DiskStatus(context.Context) (model.DiskStatus, error) {
	return model.DiskStatus{}, nil
}

func (*junkStubEngine) DiskChildren(context.Context, model.DiskChildrenQuery) (model.DiskChildrenPage, error) {
	return model.DiskChildrenPage{}, nil
}

func (*junkStubEngine) DiskTypes(context.Context, string) (model.DiskTypeReport, error) {
	return model.DiskTypeReport{}, nil
}

func (*junkStubEngine) DiskTypeFiles(context.Context, model.DiskTypeFilesQuery) (model.DiskTypeFilesPage, error) {
	return model.DiskTypeFilesPage{}, nil
}

func (*junkStubEngine) DiskCategories(context.Context) (model.DiskCategories, error) {
	return model.DiskCategories{}, nil
}

func (*junkStubEngine) DiskSaveCategories(context.Context, []model.DiskCategory) (model.DiskCategories, error) {
	return model.DiskCategories{}, nil
}

func (*junkStubEngine) DiskClear(context.Context) error {
	return nil
}

func (*junkStubEngine) DiskMoveToTrash(context.Context, string) (fnos.MoveToTrashResult, error) {
	return fnos.MoveToTrashResult{}, nil
}

func (*junkStubEngine) TargetedScan(context.Context, model.TargetedQuery, func(privsep.Progress)) (*model.TargetedReport, error) {
	return &model.TargetedReport{}, nil
}

func (*junkStubEngine) TargetedMoveToTrash(context.Context, []string) (fnos.TrashMoveResult, error) {
	return fnos.TrashMoveResult{}, nil
}

func (*junkStubEngine) TrashChildren(context.Context, string) ([]model.TrashEntry, error) {
	return []model.TrashEntry{}, nil
}

func (*junkStubEngine) TrashPurgePaths(context.Context, []string, bool) (fnos.PurgeResult, error) {
	return fnos.PurgeResult{}, nil
}

func (*junkStubEngine) TrashPurgeExpired(context.Context, int, bool, time.Time) (fnos.PurgeResult, error) {
	return fnos.PurgeResult{}, nil
}

func (*junkStubEngine) DockerInspect(context.Context) (fnos.Snapshot, error) {
	return fnos.Snapshot{}, nil
}

func (*junkStubEngine) DockerPrune(context.Context, []string, []string, bool) (fnos.PruneResult, error) {
	return fnos.PruneResult{}, nil
}

func newJunkServer(t *testing.T, engine *junkStubEngine) *Server {
	t.Helper()
	s := &Server{Engine: engine}
	s.junkReport = &model.JunkReport{
		ID:         "s-test",
		TotalCount: 2,
		TotalBytes: 300,
		Entries: []model.JunkEntry{
			{Path: "/vol1/a/Thumbs.db", SizeBytes: 100},
			{Path: "/vol1/b/.DS_Store", SizeBytes: 200},
		},
	}
	return s
}

func postJunkDelete(t *testing.T, s *Server, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/junk/delete", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleJunkDelete(rec, req)

	var payload map[string]any
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("响应解析失败: %v", err)
		}
	}
	return rec, payload
}

// 不在最近一次扫描结果中的路径必须被拒绝，命中的条目才交给执行器。
func TestJunkDeleteIntersectsReport(t *testing.T) {
	engine := &junkStubEngine{result: fnos.JunkDeleteResult{Removed: 2, Bytes: 300, Executed: true}}
	s := newJunkServer(t, engine)

	rec, payload := postJunkDelete(t, s, `{"paths":["/vol1/a/Thumbs.db","/vol1/b/./.DS_Store","/etc/passwd"],"execute":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(engine.paths) != 2 {
		t.Fatalf("交给执行器的路径 = %v", engine.paths)
	}
	if engine.dryRun {
		t.Fatal("execute=true 时不应按 dryRun 处理")
	}
	if rejected := payload["rejected"]; rejected != float64(1) {
		t.Fatalf("rejected = %v", rejected)
	}
	if len(s.junkReport.Entries) != 0 || s.junkReport.TotalCount != 0 || s.junkReport.TotalBytes != 0 {
		t.Fatalf("删除后报告未收缩: %+v", s.junkReport)
	}
}

func TestJunkDeleteDefaultsToDryRun(t *testing.T) {
	engine := &junkStubEngine{result: fnos.JunkDeleteResult{Executed: false}}
	s := newJunkServer(t, engine)

	rec, _ := postJunkDelete(t, s, `{"paths":["/vol1/a/Thumbs.db"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if !engine.dryRun {
		t.Fatal("缺省 execute 时应按 dryRun 处理")
	}
	if len(s.junkReport.Entries) != 2 {
		t.Fatalf("dryRun 不应修改报告: %+v", s.junkReport)
	}
}

func TestJunkDeleteKeepsFailedEntries(t *testing.T) {
	engine := &junkStubEngine{result: fnos.JunkDeleteResult{
		Removed:     1,
		Bytes:       100,
		Executed:    true,
		FailedPaths: []string{"/vol1/b/.DS_Store"},
	}}
	s := newJunkServer(t, engine)

	rec, _ := postJunkDelete(t, s, `{"paths":["/vol1/a/Thumbs.db","/vol1/b/.DS_Store"],"execute":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if len(s.junkReport.Entries) != 1 || s.junkReport.Entries[0].Path != "/vol1/b/.DS_Store" {
		t.Fatalf("失败条目未保留: %+v", s.junkReport.Entries)
	}
	if s.junkReport.TotalBytes != 200 {
		t.Fatalf("统计未同步: %d", s.junkReport.TotalBytes)
	}
}

func TestJunkDeleteRejectsUnknownOnly(t *testing.T) {
	engine := &junkStubEngine{}
	s := newJunkServer(t, engine)

	rec, _ := postJunkDelete(t, s, `{"paths":["/etc/passwd"],"execute":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400", rec.Code)
	}
	if len(engine.paths) != 0 {
		t.Fatalf("执行器不应收到任何路径: %v", engine.paths)
	}
}

func TestJunkDeleteRejectsEmptyPaths(t *testing.T) {
	s := newJunkServer(t, &junkStubEngine{})
	rec, _ := postJunkDelete(t, s, `{"paths":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400", rec.Code)
	}
}
