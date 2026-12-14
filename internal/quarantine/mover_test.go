package quarantine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalMoverLifecycle(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vol1")
	target := filepath.Join(root, "app-a")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}

	mover, err := NewLocalMover(filepath.Join(base, "data"), []string{root})
	if err != nil {
		t.Fatalf("构造执行器失败: %v", err)
	}

	ctx := context.Background()
	entries, problems, err := mover.Plan(ctx, "q-test", []Target{{Path: target, AppName: "app-a"}})
	if err != nil || len(problems) != 0 || len(entries) != 1 {
		t.Fatalf("计划异常: entries=%d problems=%v err=%v", len(entries), problems, err)
	}

	moved := applyEntries(t, mover.Move, entries)
	if moved[0].Status != EntryMoved {
		t.Fatalf("移动状态 = %s，错误: %s", moved[0].Status, moved[0].Error)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("目标应已离开原位置")
	}

	restored := applyEntries(t, mover.Restore, moved)
	if restored[0].Status != EntryRestored {
		t.Fatalf("还原状态 = %s，错误: %s", restored[0].Status, restored[0].Error)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("目标未还原: %v", err)
	}

	again, _, err := mover.Plan(ctx, "q-test-2", []Target{{Path: target, AppName: "app-a"}})
	if err != nil {
		t.Fatal(err)
	}
	purged := applyEntries(t, mover.Purge, applyEntries(t, mover.Move, again))
	if purged[0].Status != EntryPurged {
		t.Fatalf("释放状态 = %s，错误: %s", purged[0].Status, purged[0].Error)
	}
	if _, err := os.Stat(filepath.Dir(purged[0].StoredPath)); !os.IsNotExist(err) {
		t.Fatal("隔离目录应已释放")
	}
}

func TestLocalMoverRejectsForeignStoredPath(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vol1")
	target := filepath.Join(root, "app-a")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}

	mover, err := NewLocalMover(filepath.Join(base, "data"), []string{root})
	if err != nil {
		t.Fatal(err)
	}

	entries, _, err := mover.Plan(context.Background(), "q-test", []Target{{Path: target, AppName: "app-a"}})
	if err != nil {
		t.Fatal(err)
	}
	entries[0].StoredPath = filepath.Join(base, "outside", "01-app-a")

	result := applyEntries(t, mover.Move, entries)
	if result[0].Status != EntryFailed {
		t.Fatalf("越界存放路径应被拒绝，实际状态 %s", result[0].Status)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("被拒绝的条目不应移动目标")
	}
}

func applyEntries(
	t *testing.T,
	run func(context.Context, []Entry, func(int, Entry) error) error,
	entries []Entry,
) []Entry {
	t.Helper()

	out := make([]Entry, len(entries))
	if err := run(context.Background(), entries, func(i int, entry Entry) error {
		out[i] = entry
		return nil
	}); err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	return out
}
