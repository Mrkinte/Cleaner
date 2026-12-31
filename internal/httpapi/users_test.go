package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrkinte/cleaner/internal/config"
	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/store"
)

type usersStubEngine struct {
	junkStubEngine
	names     []string
	whitelist []string
	result    fnos.UserDeleteResult
}

func (e *usersStubEngine) DeleteAppUsers(_ context.Context, usernames []string, whitelist []string) (fnos.UserDeleteResult, error) {
	e.names = append([]string(nil), usernames...)
	e.whitelist = append([]string(nil), whitelist...)
	return e.result, nil
}

func TestUsersDeleteIntersectsReport(t *testing.T) {
	root := t.TempDir()
	st, err := store.New(root)
	if err != nil {
		t.Fatalf("创建 store 失败: %v", err)
	}
	report := &model.Report{
		ID: "s-users",
		Users: []model.AppUser{
			{Username: "aurora-desk", Risk: model.RiskSafe},
			{Username: "atlas-fnos", Risk: model.RiskReview},
			{Username: "cleaner", Risk: model.RiskForbidden},
		},
	}
	if err := st.Save(report); err != nil {
		t.Fatalf("保存报告失败: %v", err)
	}

	engine := &usersStubEngine{
		result: fnos.UserDeleteResult{Removed: 1},
	}
	cfg := config.Default()
	cfg.Whitelist = []string{"keep"}
	s := &Server{
		Config: config.NewHolder(cfg),
		Store:  st,
		Engine: engine,
	}

	body := `{"scanId":"s-users","usernames":["aurora-desk","atlas-fnos","cleaner","ghost","aurora-desk"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/users/delete", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body = %s", rec.Code, rec.Body.String())
	}

	if len(engine.names) != 1 || engine.names[0] != "aurora-desk" {
		t.Fatalf("交给执行器的用户 = %v", engine.names)
	}
	if len(engine.whitelist) != 1 || engine.whitelist[0] != "keep" {
		t.Fatalf("白名单未透传: %v", engine.whitelist)
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("响应解析失败: %v", err)
	}
	if payload["removed"] != float64(1) || payload["failed"] != float64(0) || payload["rejected"] != float64(3) {
		t.Fatalf("响应内容错误: %v", payload)
	}
}

func TestUsersDeleteRejectsUnknown(t *testing.T) {
	root := t.TempDir()
	st, err := store.New(root)
	if err != nil {
		t.Fatalf("创建 store 失败: %v", err)
	}
	if err := st.Save(&model.Report{ID: "s-empty"}); err != nil {
		t.Fatalf("保存报告失败: %v", err)
	}
	s := &Server{
		Config: config.NewHolder(config.Default()),
		Store:  st,
		Engine: &usersStubEngine{},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/users/delete", strings.NewReader(`{"scanId":"s-empty","usernames":["ghost"]}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400, body = %s", rec.Code, rec.Body.String())
	}
}
