package task

import (
	"context"
	"testing"
	"time"
)

func waitDone(t *testing.T, m *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := m.Get(id); ok && snap.Status != Running {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("任务 %s 未在期限内完成", id)
}

func TestFinishedTaskExpires(t *testing.T) {
	m := NewManager()
	m.Retention = 20 * time.Millisecond

	snap := m.Start("scan", func(context.Context, func(int, string)) (any, error) {
		return "ok", nil
	})
	waitDone(t, m, snap.ID)

	time.Sleep(100 * time.Millisecond)
	if _, ok := m.Get(snap.ID); ok {
		t.Fatal("已完成任务到期后仍留在内存中")
	}
}

func TestFinishedTasksCapped(t *testing.T) {
	m := NewManager()
	m.Retention = time.Hour
	m.MaxFinished = 2

	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		snap := m.Start("scan", func(context.Context, func(int, string)) (any, error) {
			return i, nil
		})
		waitDone(t, m, snap.ID)
		ids = append(ids, snap.ID)
	}

	for _, id := range ids[:2] {
		if _, ok := m.Get(id); ok {
			t.Fatalf("超出上限的旧任务 %s 未被清理", id)
		}
	}
	for _, id := range ids[2:] {
		if _, ok := m.Get(id); !ok {
			t.Fatalf("最近完成的任务 %s 不应被清理", id)
		}
	}
}
