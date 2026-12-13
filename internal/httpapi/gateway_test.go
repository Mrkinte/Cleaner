package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWithBasePathRewrite(t *testing.T) {
	var got string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	})
	handler := withBasePath("/app/cleaner", next)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/cleaner/api/health?x=1", nil))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("状态码 = %d，期望 204", rec.Code)
	}
	if got != "/api/health" {
		t.Fatalf("转发路径 = %q，期望 /api/health", got)
	}
}

func TestWithBasePathRedirect(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("无斜杠的前缀不应转发到内部路由")
	})
	handler := withBasePath("/app/cleaner", next)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/cleaner?x=1", nil))

	if rec.Code != http.StatusPermanentRedirect {
		t.Fatalf("状态码 = %d，期望 308", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/app/cleaner/?x=1" {
		t.Fatalf("Location = %q", location)
	}
}

func TestWithBasePathRejectsOutside(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("前缀之外的请求不应转发")
	})
	handler := withBasePath("/app/cleaner", next)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d，期望 404", rec.Code)
	}
}

func TestWithGatewayAuth(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := withGatewayAuth(next)

	cases := []struct {
		name   string
		uid    string
		admin  string
		status int
	}{
		{name: "缺少用户头", status: http.StatusForbidden},
		{name: "非管理员", uid: "1000", admin: "false", status: http.StatusForbidden},
		{name: "管理员", uid: "1000", admin: "true", status: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
			if tc.uid != "" {
				req.Header.Set("X-Trim-Userid", tc.uid)
			}
			if tc.admin != "" {
				req.Header.Set("X-Trim-Isadmin", tc.admin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("状态码 = %d，期望 %d", rec.Code, tc.status)
			}
		})
	}
}

func TestHandlerBasePathAndGateway(t *testing.T) {
	s := &Server{Version: "test", BasePath: "/app/cleaner", GatewayAuth: true}
	handler := s.Handler()

	authorized := httptest.NewRequest(http.MethodGet, "/app/cleaner/api/health", nil)
	authorized.Header.Set("X-Trim-Userid", "1000")
	authorized.Header.Set("X-Trim-Isadmin", "true")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authorized)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员访问状态码 = %d，期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"test"`) {
		t.Fatalf("响应未包含版本号: %s", rec.Body.String())
	}

	anonymous := httptest.NewRequest(http.MethodGet, "/app/cleaner/api/health", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, anonymous)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("匿名访问状态码 = %d，期望 403", rec.Code)
	}

	outside := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	outside.Header.Set("X-Trim-Userid", "1000")
	outside.Header.Set("X-Trim-Isadmin", "true")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, outside)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("前缀外访问状态码 = %d，期望 404", rec.Code)
	}
}

func TestSpaIndexInjectsBase(t *testing.T) {
	s := &Server{
		BasePath: "/app/cleaner",
		Assets: fstest.MapFS{
			"index.html": &fstest.MapFile{
				Data: []byte(`<base href="__APP_BASE_HREF__" /><script>window.__APP_BASE__ = "__APP_BASE_PATH__";</script>`),
			},
		},
	}
	handler := s.Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/cleaner/trash", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "__APP_BASE_HREF__") || strings.Contains(body, "__APP_BASE_PATH__") {
		t.Fatalf("占位符未被替换: %s", body)
	}
	if strings.Count(body, "/app/cleaner/") != 2 {
		t.Fatalf("注入前缀次数不正确: %s", body)
	}
}
