package quarantine

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// 同秒生成的批次 ID 必须唯一。
func TestBatchID(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	manager := &Manager{Store: store}
	now := time.Date(2026, 12, 15, 19, 34, 1, 0, time.Local)

	first := manager.nextBatchID(now)
	if first != "2026-12-15-193401" {
		t.Fatalf("批次 ID = %q", first)
	}
	if err := store.Save(&Batch{ID: first}); err != nil {
		t.Fatalf("保存批次失败: %v", err)
	}

	second := manager.nextBatchID(now)
	if second != "2026-12-15-193401-2" {
		t.Fatalf("同秒第二个批次 ID = %q", second)
	}

	// 重启后仍需避开已存在的记录。
	restarted := &Manager{Store: store}
	if got := restarted.nextBatchID(now); got != "2026-12-15-193401-2" {
		t.Fatalf("重启后批次 ID = %q", got)
	}
}

// 新建批次必须按当前配置计算过期时间，而不是启动时的快照。
func TestRetentionHotReload(t *testing.T) {
	days := 7
	manager := &Manager{
		Retention: func() time.Duration { return time.Duration(days) * 24 * time.Hour },
	}

	first, _, err := manager.Plan(context.Background(), nil)
	if err != nil {
		t.Fatalf("Plan 失败: %v", err)
	}
	if got := first.ExpiresAt.Sub(first.CreatedAt); got != 7*24*time.Hour {
		t.Fatalf("初始保留时长为 %v", got)
	}

	days = 30
	second, _, err := manager.Plan(context.Background(), nil)
	if err != nil {
		t.Fatalf("Plan 失败: %v", err)
	}
	if got := second.ExpiresAt.Sub(second.CreatedAt); got != 30*24*time.Hour {
		t.Fatalf("配置变更后保留时长为 %v", got)
	}
}

func TestRetentionFallback(t *testing.T) {
	cases := []struct {
		name      string
		retention func() time.Duration
	}{
		{"未配置", nil},
		{"零值", func() time.Duration { return 0 }},
		{"负值", func() time.Duration { return -time.Hour }},
	}
	for _, c := range cases {
		manager := &Manager{Retention: c.retention}
		if got := manager.retention(); got != defaultRetention {
			t.Fatalf("%s: 期望回退到默认值，实际 %v", c.name, got)
		}
	}
}

// 一键清理只能删除已结束的记录，仍持有负载的批次必须保留。
func TestClearArchives(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	manager := &Manager{Store: store}

	statuses := []BatchStatus{BatchActive, BatchPartial, BatchRestored, BatchPurged, BatchFailed}
	for i, status := range statuses {
		batch := &Batch{
			ID:        fmt.Sprintf("q-test-%d", i),
			Status:    status,
			CreatedAt: time.Now(),
			Entries:   []Entry{},
		}
		if err := store.Save(batch); err != nil {
			t.Fatalf("保存批次失败: %v", err)
		}
	}

	result, err := manager.ClearArchives()
	if err != nil {
		t.Fatalf("ClearArchives 失败: %v", err)
	}
	if result.Deleted != 3 || result.Skipped != 2 || result.Failed != 0 {
		t.Fatalf("清理结果异常: %+v", result)
	}

	left, err := store.List()
	if err != nil {
		t.Fatalf("读取批次失败: %v", err)
	}
	if len(left) != 2 {
		t.Fatalf("剩余批次 = %d, want 2", len(left))
	}
	for _, batch := range left {
		if batch.Status != BatchActive && batch.Status != BatchPartial {
			t.Fatalf("错误保留了批次 %s（%s）", batch.ID, batch.Status)
		}
	}
}
