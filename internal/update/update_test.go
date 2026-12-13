package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestParseReleaseVersion(t *testing.T) {
	cases := []struct {
		input string
		want  releaseVersion
		ok    bool
	}{
		{"v0.2.4", releaseVersion{0, 2, 4}, true},
		{"V1.2.3", releaseVersion{1, 2, 3}, true},
		{"1.2", releaseVersion{1, 2, 0}, true},
		{"1", releaseVersion{1, 0, 0}, true},
		{"1.2.3.4", releaseVersion{1, 2, 3}, true},
		{"0.2.4-dev+abc", releaseVersion{0, 2, 4}, true},
		{"dev", releaseVersion{}, false},
		{"", releaseVersion{}, false},
		{"v", releaseVersion{}, false},
		{"1.x.3", releaseVersion{}, false},
		{"1.2.3.4.5", releaseVersion{}, false},
	}

	for _, c := range cases {
		got, ok := parseReleaseVersion(c.input)
		if ok != c.ok || got != c.want {
			t.Fatalf("parseReleaseVersion(%q) = %+v, %v; want %+v, %v", c.input, got, ok, c.want, c.ok)
		}
	}
}

func TestCheckFetchesLatestRelease(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") == "" {
			t.Error("请求缺少 User-Agent")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"tag_name": "v0.3.0",
			"body": "  ## 更新内容\n\n- 修复问题  ",
			"prerelease": false,
			"published_at": "2026-12-01T08:00:00Z",
			"html_url": "https://example.com/release"
		}`)
	}))
	defer server.Close()

	service := New("0.2.4")
	service.apiBase = server.URL

	result, err := service.Check(context.Background(), false)
	if err != nil {
		t.Fatalf("Check 失败: %v", err)
	}
	if result.CurrentVersion != "0.2.4" || result.LatestVersion != "0.3.0" {
		t.Fatalf("版本字段异常: %+v", result)
	}
	if !result.UpdateAvailable {
		t.Fatal("0.3.0 应判定为有更新")
	}
	if result.ReleaseNotes != "## 更新内容\n\n- 修复问题" {
		t.Fatalf("发布说明未去除首尾空白: %q", result.ReleaseNotes)
	}
	if result.ReleaseURL != "https://example.com/release" {
		t.Fatalf("发布页地址异常: %s", result.ReleaseURL)
	}
	if result.PublishedAt == nil || result.PublishedAt.IsZero() {
		t.Fatal("缺少发布时间")
	}

	// 非强制检查应命中缓存，不再请求 GitHub。
	if _, err := service.Check(context.Background(), false); err != nil {
		t.Fatalf("缓存命中失败: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("请求次数 = %d, want 1", hits.Load())
	}
}

func TestCheckSameOrOlderVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name": "v0.2.4", "body": "", "prerelease": false}`)
	}))
	defer server.Close()

	service := New("0.2.4")
	service.apiBase = server.URL

	result, err := service.Check(context.Background(), false)
	if err != nil {
		t.Fatalf("Check 失败: %v", err)
	}
	if result.UpdateAvailable {
		t.Fatal("同版本不应判定为有更新")
	}
	if result.ReleaseNotes != "" {
		t.Fatalf("空发布说明应为空串: %q", result.ReleaseNotes)
	}
}

func TestCheckMapsGitHubErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	service := New("0.2.4")
	service.apiBase = server.URL

	_, err := service.Check(context.Background(), false)
	if err == nil || err.Error() != "未找到 GitHub 仓库或尚未发布 Release" {
		t.Fatalf("错误信息异常: %v", err)
	}
}
