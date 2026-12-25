package buglist

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const sampleXML = `<?xml version="1.0" encoding="UTF-8"?>
<bugs>
  <bug id="snapshot-duplicate" status="pending" fixedIn="1.3.3">
    <title> 文件快照导致空间分析重复统计 </title>
    <issue>12</issue>
  </bug>
  <bug id="layout-broken" status="Fixing">
    <title>前端布局错乱</title>
  </bug>
  <bug id="unknown-status" status="whatever">
    <title>状态未知的条目</title>
  </bug>
  <bug id="empty-title" status="planned">
    <title> </title>
  </bug>
</bugs>`

func TestParseNormalizes(t *testing.T) {
	items, err := parse([]byte(sampleXML))
	if err != nil {
		t.Fatalf("parse 失败: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("条目数 = %d, want 3", len(items))
	}

	first := items[0]
	if first.ID != "snapshot-duplicate" || first.Title != "文件快照导致空间分析重复统计" ||
		first.Status != StatusPending || first.FixedIn != "1.3.3" || first.Issue != 12 {
		t.Fatalf("首条不符合预期: %+v", first)
	}
	if items[1].Status != StatusFixing || items[1].Issue != 0 {
		t.Fatalf("状态应转为小写且无 issue: %+v", items[1])
	}
	if items[2].Status != StatusPlanned {
		t.Fatalf("未知状态应回退为待修复: %+v", items[2])
	}
}

func TestParseRejectsInvalidXML(t *testing.T) {
	if _, err := parse([]byte("<other></other>")); err == nil {
		t.Fatal("根节点不是 bugs 应报错")
	}
	if _, err := parse([]byte("not xml")); err == nil {
		t.Fatal("非法内容应报错")
	}
}

func TestListCachesResult(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/v5/repos/marjin/UpdateServer/raw/cleaner-bug.xml" {
			t.Errorf("请求路径异常: %s", r.URL.Path)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("请求缺少 User-Agent")
		}
		fmt.Fprint(w, sampleXML)
	}))
	defer server.Close()

	service := New()
	service.apiBase = server.URL

	first := service.List(context.Background())
	if !first.Available || first.Stale || len(first.Items) != 3 {
		t.Fatalf("首次结果异常: %+v", first)
	}
	second := service.List(context.Background())
	if !second.Available || len(second.Items) != 3 {
		t.Fatalf("缓存结果异常: %+v", second)
	}
	if hits.Load() != 1 {
		t.Fatalf("缓存期内不应重复请求，实际请求 %d 次", hits.Load())
	}
}

func TestListFallback(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()

	service := New()
	service.apiBase = failing.URL
	report := service.List(context.Background())
	if report.Available || report.Stale || len(report.Items) != 0 {
		t.Fatalf("首次失败结果异常: %+v", report)
	}

	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, sampleXML)
	}))
	defer ok.Close()

	service.lastFailure = ""
	service.apiBase = ok.URL
	report = service.List(context.Background())
	if !report.Available || report.Stale || len(report.Items) != 3 {
		t.Fatalf("成功结果异常: %+v", report)
	}

	// 缓存过期后拉取失败，应回退到旧结果并标记 stale。
	service.apiBase = failing.URL
	service.fetchedAt = time.Now().Add(-2 * cacheDuration)
	service.lastFailure = ""
	report = service.List(context.Background())
	if !report.Available || !report.Stale || len(report.Items) != 3 {
		t.Fatalf("失败回退结果异常: %+v", report)
	}
}
