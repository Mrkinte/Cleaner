package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

type diskStubEngine struct {
	junkStubEngine
	lastQuery     model.DiskChildrenQuery
	lastTrashPath string
	trashErr      error
	overview      model.DiskOverview
}

func (e *diskStubEngine) DiskMoveToTrash(_ context.Context, path string) (fnos.MoveToTrashResult, error) {
	e.lastTrashPath = path
	if e.trashErr != nil {
		return fnos.MoveToTrashResult{}, e.trashErr
	}
	return fnos.MoveToTrashResult{Path: path, TrashPath: "/trash" + path}, nil
}

func (e *diskStubEngine) DiskOverview(context.Context) (model.DiskOverview, error) {
	return e.overview, nil
}

func (e *diskStubEngine) DiskChildren(_ context.Context, query model.DiskChildrenQuery) (model.DiskChildrenPage, error) {
	e.lastQuery = query
	return model.DiskChildrenPage{
		Parent: model.DiskNode{Name: "vol1", Path: query.Path, IsDir: true},
		Items:  []model.DiskNode{{Name: "a", Path: "/vol1/a"}},
		Total:  120,
	}, nil
}

func (e *diskStubEngine) DiskClear(context.Context) error {
	return nil
}

func TestDiskChildrenQueryParsing(t *testing.T) {
	engine := &diskStubEngine{}
	s := &Server{Engine: engine}

	req := httptest.NewRequest(http.MethodGet, "/api/disk/children?path=%2Fvol1&sort=items&order=asc&offset=20&limit=50", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}
	want := model.DiskChildrenQuery{Path: "/vol1", Sort: "items", Desc: false, Offset: 20, Limit: 50}
	if engine.lastQuery != want {
		t.Fatalf("解析结果 = %+v, want %+v", engine.lastQuery, want)
	}

	var page model.DiskChildrenPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("响应解析失败: %v", err)
	}
	if page.Total != 120 || len(page.Items) != 1 || page.Items[0].Name != "a" {
		t.Fatalf("响应内容 = %+v", page)
	}
}

func TestDiskOverviewAndClear(t *testing.T) {
	engine := &diskStubEngine{overview: model.DiskOverview{Scanned: true, DBSizeBytes: 2048}}
	s := &Server{Engine: engine}

	req := httptest.NewRequest(http.MethodGet, "/api/disk/overview", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Overview 状态码 = %d", rec.Code)
	}
	var overview model.DiskOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatalf("Overview 响应解析失败: %v", err)
	}
	if !overview.Scanned || overview.DBSizeBytes != 2048 {
		t.Fatalf("Overview 响应 = %+v", overview)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/disk/data", nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Clear 状态码 = %d", rec.Code)
	}
}

func TestDiskMoveToTrash(t *testing.T) {
	engine := &diskStubEngine{}
	s := &Server{Engine: engine}
	req := httptest.NewRequest(http.MethodPost, "/api/disk/move-to-trash", strings.NewReader(`{"path":"/vol1/1000/Share/a"}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}
	if engine.lastTrashPath != "/vol1/1000/Share/a" {
		t.Fatalf("path = %q", engine.lastTrashPath)
	}

	engine = &diskStubEngine{trashErr: &model.InvalidError{Message: "该位置不建议删除"}}
	s = &Server{Engine: engine}
	req = httptest.NewRequest(http.MethodPost, "/api/disk/move-to-trash", strings.NewReader(`{"path":"/vol1"}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("InvalidError 状态码 = %d", rec.Code)
	}
}
