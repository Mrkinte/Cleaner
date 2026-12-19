package fnos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mrkinte/cleaner/internal/model"
)

func TestMoveToTrashPreservesRelativePath(t *testing.T) {
	vol := t.TempDir()
	userRoot := filepath.Join(vol, "1000")
	src := filepath.Join(userRoot, "Share", "sub", "a.txt")
	mustWrite(t, src, "hello")
	trash := Trash{Layout: Layout{Volumes: []string{vol}}}

	result, err := trash.MoveToTrash(context.Background(), src)
	if err != nil {
		t.Fatalf("MoveToTrash 失败: %v", err)
	}
	want := filepath.Join(userRoot, TrashRel, "Share", "sub", "a.txt")
	if result.TrashPath != want {
		t.Fatalf("TrashPath = %q, want %q", result.TrashPath, want)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("源文件仍存在: %v", err)
	}
	data, err := os.ReadFile(want)
	if err != nil || string(data) != "hello" {
		t.Fatalf("回收站文件内容异常: %q, %v", data, err)
	}

	dir := filepath.Join(userRoot, "Share", "dir")
	mustWrite(t, filepath.Join(dir, "b.txt"), "world")
	result, err = trash.MoveToTrash(context.Background(), dir)
	if err != nil {
		t.Fatalf("移动目录失败: %v", err)
	}
	wantDir := filepath.Join(userRoot, TrashRel, "Share", "dir")
	if result.TrashPath != wantDir {
		t.Fatalf("目录 TrashPath = %q, want %q", result.TrashPath, wantDir)
	}
	if _, err := os.Stat(filepath.Join(wantDir, "b.txt")); err != nil {
		t.Fatalf("回收站目录内容缺失: %v", err)
	}
}

func TestMoveToTrashRejectsProtectedPaths(t *testing.T) {
	vol := t.TempDir()
	trash := Trash{Layout: Layout{Volumes: []string{vol}}}
	cases := []string{
		vol,
		filepath.Join(vol, "1000"),
		filepath.Join(vol, "1000", ".@#local", "trash", "Share", "a"),
		filepath.Join(vol, "1000", "@appdata", "a"),
		filepath.Join(vol, "@appcenter", "a"),
		filepath.Join(vol, "1000", "Share", "..", "..", "1000"),
	}
	for _, p := range cases {
		_, err := trash.MoveToTrash(context.Background(), p)
		var invalid *model.InvalidError
		if !errors.As(err, &invalid) {
			t.Errorf("路径 %q 应被拒绝，err = %v", p, err)
		}
	}
}

func TestMoveToTrashUniqueName(t *testing.T) {
	vol := t.TempDir()
	userRoot := filepath.Join(vol, "1000")
	src := filepath.Join(userRoot, "Share", "a.txt")
	mustWrite(t, src, "new")
	occupied := filepath.Join(userRoot, TrashRel, "Share", "a.txt")
	mustWrite(t, occupied, "old")

	trash := Trash{Layout: Layout{Volumes: []string{vol}}}
	result, err := trash.MoveToTrash(context.Background(), src)
	if err != nil {
		t.Fatalf("MoveToTrash 失败: %v", err)
	}
	want := filepath.Join(userRoot, TrashRel, "Share", "a (1).txt")
	if result.TrashPath != want {
		t.Fatalf("TrashPath = %q, want %q", result.TrashPath, want)
	}
	if data, _ := os.ReadFile(occupied); string(data) != "old" {
		t.Fatalf("原有回收站文件被覆盖: %q", data)
	}
}

func TestMoveToTrashRejectsSymlinkAncestor(t *testing.T) {
	vol := t.TempDir()
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "victim.txt"), "safe")
	userRoot := filepath.Join(vol, "1000")
	if err := os.MkdirAll(filepath.Join(userRoot, "Share"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(userRoot, "Share", "link")); err != nil {
		t.Skipf("无法创建符号链接: %v", err)
	}

	trash := Trash{Layout: Layout{Volumes: []string{vol}}}
	_, err := trash.MoveToTrash(context.Background(), filepath.Join(userRoot, "Share", "link", "victim.txt"))
	var invalid *model.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("符号链接路径应被拒绝，err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "victim.txt")); err != nil {
		t.Fatalf("符号链接目标不应被移动: %v", err)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
