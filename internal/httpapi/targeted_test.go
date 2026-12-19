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
)

type targetedStubEngine struct {
	junkStubEngine
	lastPaths []string
	move      fnos.TrashMoveResult
}

func (e *targetedStubEngine) TargetedMoveToTrash(_ context.Context, paths []string) (fnos.TrashMoveResult, error) {
	e.lastPaths = append([]string(nil), paths...)
	return e.move, nil
}

func newTargetedServer(engine *targetedStubEngine) *Server {
	s := &Server{Engine: engine}
	s.targetedReport = &model.TargetedReport{
		ID:         "t-test",
		TotalCount: 3,
		TotalBytes: 600,
		Entries: []model.TargetedEntry{
			{Path: "/vol1/1000/share/a.log", Name: "a.log", SizeBytes: 300, ModifiedAt: time.Unix(300, 0)},
			{Path: "/vol1/1000/share/b.log", Name: "b.log", SizeBytes: 100, ModifiedAt: time.Unix(100, 0)},
			{Path: "/vol1/1000/share/sub", Name: "sub", IsDir: true, SizeBytes: 200, ModifiedAt: time.Unix(200, 0)},
		},
	}
	return s
}

func TestTargetedEntriesPagination(t *testing.T) {
	s := newTargetedServer(&targetedStubEngine{})
	req := httptest.NewRequest(http.MethodGet, "/api/targeted/entries?offset=1&limit=1&sort=size&order=desc", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}
	var page model.TargetedEntryPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Items) != 1 || page.Items[0].Name != "sub" {
		t.Fatalf("分页结果 = %+v", page)
	}
}

func TestTargetedGetWithoutScan(t *testing.T) {
	s := &Server{Engine: &targetedStubEngine{}}
	req := httptest.NewRequest(http.MethodGet, "/api/targeted", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, want 404", rec.Code)
	}
}

func TestTargetedMoveToTrashIntersectsReport(t *testing.T) {
	engine := &targetedStubEngine{move: fnos.TrashMoveResult{
		Moved: []string{"/vol1/1000/share/a.log"},
		Failed: []fnos.TrashMoveFailure{
			{Path: "/vol1/1000/share/sub", Reason: "拒绝"},
		},
	}}
	s := newTargetedServer(engine)
	body := `{"paths":["/vol1/1000/share/a.log","/vol1/1000/share/sub","/etc/passwd"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/targeted/move-to-trash", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(engine.lastPaths) != 2 {
		t.Fatalf("交给执行器的路径 = %v", engine.lastPaths)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["moved"] != float64(1) || payload["bytes"] != float64(300) || payload["rejected"] != float64(1) || payload["failed"] != float64(1) {
		t.Fatalf("响应 = %v", payload)
	}
	if len(s.targetedReport.Entries) != 2 || s.targetedReport.TotalCount != 2 || s.targetedReport.TotalBytes != 300 {
		t.Fatalf("扫描结果未同步: %+v", s.targetedReport)
	}
}

func TestTargetedMoveToTrashRejectsUnknown(t *testing.T) {
	engine := &targetedStubEngine{}
	s := newTargetedServer(engine)
	req := httptest.NewRequest(http.MethodPost, "/api/targeted/move-to-trash", strings.NewReader(`{"paths":["/etc/passwd"]}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400", rec.Code)
	}
	if len(engine.lastPaths) != 0 {
		t.Fatalf("执行器不应收到路径: %v", engine.lastPaths)
	}
}
