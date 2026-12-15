package httpapi

import (
	"testing"

	"github.com/mrkinte/cleaner/internal/model"
)

func TestWithoutJunkPaths(t *testing.T) {
	rep := &model.JunkReport{
		ID:         "s-test",
		TotalCount: 3,
		TotalBytes: 600,
		Warnings:   []string{"跳过了一个目录"},
		Entries: []model.JunkEntry{
			{Path: "/vol1/a/Thumbs.db", SizeBytes: 100},
			{Path: "/vol1/b/.DS_Store", SizeBytes: 200},
			{Path: "/vol1/c/desktop.ini", SizeBytes: 300},
		},
	}

	next := withoutJunkPaths(rep, map[string]struct{}{
		"/vol1/b/.DS_Store": {},
	})

	if len(next.Entries) != 2 {
		t.Fatalf("条目数 = %d, want 2", len(next.Entries))
	}
	if next.TotalCount != 2 || next.TotalBytes != 400 {
		t.Fatalf("统计未同步: count=%d bytes=%d", next.TotalCount, next.TotalBytes)
	}
	if next.ID != rep.ID || len(next.Warnings) != 1 {
		t.Fatalf("报告元信息丢失: %+v", next)
	}

	// 原报告必须保持不变，旧指针可能仍被其他请求使用。
	if len(rep.Entries) != 3 || rep.TotalCount != 3 || rep.TotalBytes != 600 {
		t.Fatalf("原报告被修改: %+v", rep)
	}
}
