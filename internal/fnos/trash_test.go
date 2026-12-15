package fnos

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 只允许删除与回收站枚举结果完全一致的路径。
func TestPurgePathsOnlyEnumerated(t *testing.T) {
	vol := t.TempDir()
	bucket := filepath.Join(vol, "1000", TrashRel, "ShareA")
	mustMkdir(t, bucket)

	inside := writeFile(t, bucket, "a.txt")
	outside := writeFile(t, filepath.Join(vol, "1000", "ShareA"), "b.txt")
	traversal := filepath.Join(bucket, "..", "ShareB", "c.txt")

	trash := Trash{Layout: Layout{Volumes: []string{vol}}}
	ctx := context.Background()

	dry, err := trash.PurgePaths(ctx, []string{inside, outside, traversal}, true)
	if err != nil {
		t.Fatalf("dryRun 失败: %v", err)
	}
	if dry.Removed != 1 || dry.Failed != 2 {
		t.Fatalf("dryRun 结果异常: %+v", dry)
	}
	if _, err := os.Stat(inside); err != nil {
		t.Fatalf("dryRun 不应删除文件: %v", err)
	}

	result, err := trash.PurgePaths(ctx, []string{inside, outside, traversal}, false)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if result.Removed != 1 || result.Failed != 2 {
		t.Fatalf("执行结果异常: %+v", result)
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Fatalf("回收站条目应被删除, err = %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("回收站之外的路径不能删除: %v", err)
	}
}

func TestPurgePathsRequiresPaths(t *testing.T) {
	trash := Trash{Layout: Layout{Volumes: []string{t.TempDir()}}}
	if _, err := trash.PurgePaths(context.Background(), nil, true); err == nil {
		t.Fatal("空路径列表应报错")
	}
}

func TestPurgeOlderThanRequiresRetention(t *testing.T) {
	trash := Trash{Layout: Layout{Volumes: []string{t.TempDir()}}}
	if _, err := trash.PurgeOlderThan(context.Background(), 0, true, time.Now()); err == nil {
		t.Fatal("保留天数为 0 时应拒绝执行")
	}
}
