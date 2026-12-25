package fnos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type captureSink struct {
	entries map[string]DiskEntry
}

func newCaptureSink() *captureSink {
	return &captureSink{entries: make(map[string]DiskEntry)}
}

func (s *captureSink) BeginDir(DiskEntry) error { return nil }

func (s *captureSink) VisitFile(file DiskEntry) error {
	s.entries[file.Path] = file
	return nil
}

func (s *captureSink) EndDir(dir DiskEntry) error {
	s.entries[dir.Path] = dir
	return nil
}

func TestWalkAggregates(t *testing.T) {
	vol := buildDiskTree(t)
	disk := Disk{Layout: Layout{Volumes: []string{vol}}}
	sink := newCaptureSink()

	res, err := disk.Walk(context.Background(), "", nil, sink)
	if err != nil {
		t.Fatalf("Walk 失败: %v", err)
	}
	if len(res.Roots) != 1 {
		t.Fatalf("Roots 数量 = %d, want 1", len(res.Roots))
	}

	root := res.Roots[0]
	if root.Name != "vol1" || root.Path != vol {
		t.Fatalf("根节点 = %+v", root)
	}
	if root.SizeBytes != 1150 {
		t.Fatalf("SizeBytes = %d, want 1150", root.SizeBytes)
	}
	if root.ItemCount != 7 {
		t.Fatalf("ItemCount = %d, want 7", root.ItemCount)
	}

	a := sink.entries[filepath.Join(vol, "a")]
	if a.SizeBytes != 150 || a.ItemCount != 3 || !a.IsDir {
		t.Fatalf("a 节点 = %+v", a)
	}
	if b := sink.entries[filepath.Join(vol, "b")]; b.SizeBytes != 1000 {
		t.Fatalf("b 节点 = %+v", b)
	}
	if _, ok := sink.entries[filepath.Join(vol, "link")]; ok {
		t.Fatal("符号链接不应出现在结果中")
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("不应有告警: %v", res.Warnings)
	}
}

func TestWalkSkipsSnapshotDir(t *testing.T) {
	vol := buildDiskTree(t)
	writeBytes(t, filepath.Join(vol, "@snapshot", "1000", "2026.12.25-15.51.19", "b"), "big", make([]byte, 1000))
	writeBytes(t, filepath.Join(vol, "a", "@snapshot"), "f3", make([]byte, 20))
	disk := Disk{Layout: Layout{Volumes: []string{vol}}}
	sink := newCaptureSink()

	res, err := disk.Walk(context.Background(), "", nil, sink)
	if err != nil {
		t.Fatalf("Walk 失败: %v", err)
	}
	root := res.Roots[0]
	if root.SizeBytes != 1170 {
		t.Fatalf("SizeBytes = %d, want 1170", root.SizeBytes)
	}
	if root.ItemCount != 9 {
		t.Fatalf("ItemCount = %d, want 9", root.ItemCount)
	}
	if _, ok := sink.entries[filepath.Join(vol, "@snapshot")]; ok {
		t.Fatal("存储空间根下的快照目录不应出现在结果中")
	}
	if _, ok := sink.entries[filepath.Join(vol, "a", "@snapshot", "f3")]; !ok {
		t.Fatal("非存储空间根下的同名目录不应被跳过")
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("不应有告警: %v", res.Warnings)
	}
}

func TestWalkSubdirectoryRoot(t *testing.T) {
	vol := buildDiskTree(t)
	disk := Disk{Layout: Layout{Volumes: []string{vol}}}

	res, err := disk.Walk(context.Background(), filepath.Join(vol, "a"), nil, newCaptureSink())
	if err != nil {
		t.Fatalf("Walk 失败: %v", err)
	}
	root := res.Roots[0]
	if root.Name != "a" || root.SizeBytes != 150 || root.ItemCount != 3 {
		t.Fatalf("子目录根 = %+v", root)
	}
}

func TestWalkRejectsInvalidRoot(t *testing.T) {
	vol := buildDiskTree(t)
	disk := Disk{Layout: Layout{Volumes: []string{vol}}}

	cases := map[string]string{
		"存储空间外": filepath.Dir(vol),
		"越界路径":  filepath.Join(vol, "a", "..", ".."),
		"符号链接":  filepath.Join(vol, "link"),
		"不存在":   filepath.Join(vol, "missing"),
		"相对路径":  "vol1",
	}
	for name, root := range cases {
		if _, err := disk.Walk(context.Background(), root, nil, newCaptureSink()); err == nil {
			t.Fatalf("%s 的根 %q 应被拒绝", name, root)
		}
	}
}

func TestWalkCancelled(t *testing.T) {
	vol := buildDiskTree(t)
	disk := Disk{Layout: Layout{Volumes: []string{vol}}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := disk.Walk(ctx, "", nil, newCaptureSink()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// buildDiskTree 构造 1150 字节的测试目录树与一个符号链接。
func buildDiskTree(t *testing.T) string {
	t.Helper()

	vol := filepath.Join(t.TempDir(), "vol1")
	writeBytes(t, filepath.Join(vol, "a"), "f1", make([]byte, 100))
	writeBytes(t, filepath.Join(vol, "a", "sub"), "f2", make([]byte, 50))
	writeBytes(t, filepath.Join(vol, "b"), "big", make([]byte, 1000))
	mustMkdir(t, filepath.Join(vol, "empty"))

	outside := filepath.Join(t.TempDir(), "outside.bin")
	if err := os.WriteFile(outside, make([]byte, 4096), 0o644); err != nil {
		t.Fatalf("写入外部文件失败: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(vol, "link")); err != nil {
		t.Fatalf("创建符号链接失败: %v", err)
	}
	return vol
}
