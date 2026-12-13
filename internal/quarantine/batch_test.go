package quarantine

import "testing"

func TestDeleteArchive(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	manager := &Manager{Store: store}

	archived := &Batch{ID: "q-20260101-000001", Status: BatchRestored}
	if err := store.Save(archived); err != nil {
		t.Fatalf("保存批次失败: %v", err)
	}
	if err := manager.DeleteArchive(archived.ID); err != nil {
		t.Fatalf("删除已还原记录应成功: %v", err)
	}
	if _, err := store.Load(archived.ID); err == nil {
		t.Fatal("记录仍然存在")
	}

	active := &Batch{ID: "q-20260101-000002", Status: BatchActive}
	if err := store.Save(active); err != nil {
		t.Fatalf("保存批次失败: %v", err)
	}
	if err := manager.DeleteArchive(active.ID); err == nil {
		t.Fatal("仍持有负载的批次不应允许删除记录")
	}
	if _, err := store.Load(active.ID); err != nil {
		t.Fatalf("活跃批次记录不应被删除: %v", err)
	}

	if err := manager.DeleteArchive("q-20260101-999999"); err == nil {
		t.Fatal("不存在的批次应报错")
	}
}

func TestDeleteRejectsInvalidID(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	for _, id := range []string{"../escape", "a/b", "", "q 1"} {
		if err := store.Delete(id); err == nil {
			t.Fatalf("非法 ID 应被拒绝: %q", id)
		}
	}
}
