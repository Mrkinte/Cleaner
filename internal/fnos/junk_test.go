package fnos

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/marjin/cleaner/internal/model"
)

func TestMatchJunk(t *testing.T) {
	cases := []struct {
		name string
		dir  bool
		kind model.JunkKind
		ok   bool
	}{
		{"Thumbs.db", false, model.JunkWindowsThumb, true},
		{"thumbs.db", false, model.JunkWindowsThumb, true},
		{"ehthumbs.db", false, model.JunkWindowsThumb, true},
		{"desktop.ini", false, model.JunkWindowsIni, true},
		{".DS_Store", false, model.JunkMacFinder, true},
		{"._photo.jpg", false, model.JunkMacAppleDouble, true},
		{".localized", false, model.JunkMacMeta, true},
		{".apdisk", false, model.JunkMacMeta, true},
		{".directory", false, model.JunkLinuxMeta, true},
		{".Spotlight-V100", true, model.JunkMacIndex, true},
		{".fseventsd", true, model.JunkMacIndex, true},
		{".TemporaryItems", true, model.JunkMacMeta, true},
		{"notes.db", false, "", false},
		{"photo.jpg", false, "", false},
		{"._", false, "", false},
		{".Spotlight-V100", false, "", false},
		{"Thumbs.db", true, "", false},
	}
	for _, c := range cases {
		kind, ok := MatchJunk(c.name, c.dir)
		if ok != c.ok || kind != c.kind {
			t.Fatalf("MatchJunk(%q, %v) = (%q, %v), want (%q, %v)", c.name, c.dir, kind, ok, c.kind, c.ok)
		}
	}
}

func TestJunkScanAndDelete(t *testing.T) {
	root := t.TempDir()
	vol := filepath.Join(root, "vol1")
	photos := filepath.Join(vol, "photos")
	mustMkdir(t, photos)

	thumb := writeFile(t, photos, "Thumbs.db")
	dsStore := writeFile(t, photos, ".DS_Store")
	appleDouble := writeFile(t, photos, "._photo.jpg")
	desktopIni := writeFile(t, photos, "desktop.ini")
	regular := writeFile(t, photos, "notes.db")

	// 系统与内部目录必须跳过
	writeFile(t, filepath.Join(vol, "@appdata", "app1"), "Thumbs.db")
	writeFile(t, filepath.Join(vol, ".@#local", "trash"), "Thumbs.db")
	writeFile(t, filepath.Join(vol, ".Trashes", "501"), "Thumbs.db")

	// macOS 索引目录整体作为一个条目，内部文件不单独上报
	spotlight := filepath.Join(photos, ".Spotlight-V100")
	mustMkdir(t, spotlight)
	writeFile(t, spotlight, "store.db")

	junk := Junk{Layout: Layout{Volumes: []string{vol}}}
	rep, err := junk.Scan(context.Background(), nil)
	if err != nil {
		t.Fatalf("Scan 失败: %v", err)
	}
	if rep.TotalCount != 5 {
		t.Fatalf("TotalCount = %d, want 5, entries = %+v", rep.TotalCount, rep.Entries)
	}
	want := map[string]bool{
		thumb:       true,
		dsStore:     true,
		appleDouble: true,
		desktopIni:  true,
		spotlight:   true,
	}
	for _, entry := range rep.Entries {
		if !want[entry.Path] {
			t.Fatalf("出现意外条目 %q", entry.Path)
		}
		delete(want, entry.Path)
	}
	if len(want) != 0 {
		t.Fatalf("缺少条目: %v", want)
	}

	dry := junk.Delete([]string{thumb, dsStore, spotlight}, true)
	if dry.Removed != 3 || dry.Executed {
		t.Fatalf("dryRun 结果异常: %+v", dry)
	}
	if _, err := os.Stat(thumb); err != nil {
		t.Fatalf("dryRun 不应删除文件: %v", err)
	}

	// 符号链接与卷外路径必须拒绝
	outside := writeFile(t, root, "outside.txt")
	link := filepath.Join(vol, "Thumbs.db")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("创建符号链接失败: %v", err)
	}

	result := junk.Delete([]string{thumb, dsStore, appleDouble, desktopIni, spotlight, regular, link, outside}, false)
	if result.Removed != 5 {
		t.Fatalf("Removed = %d, want 5, result = %+v", result.Removed, result)
	}
	if result.Failed != 3 {
		t.Fatalf("Failed = %d, want 3, result = %+v", result.Failed, result)
	}
	if _, err := os.Stat(regular); err != nil {
		t.Fatalf("普通 .db 文件不能被删除: %v", err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("符号链接不能被删除: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("卷外文件不能被删除: %v", err)
	}
	if _, err := os.Stat(spotlight); !os.IsNotExist(err) {
		t.Fatalf("索引目录应被删除, err = %v", err)
	}
}

func TestScanSkipsNestedMount(t *testing.T) {
	root := t.TempDir()
	vol := filepath.Join(root, "vol1")

	// 模拟 btrfs 子卷：/vol1/1000 不是挂载点，必须继续遍历
	shared := writeFile(t, filepath.Join(vol, "1000", "Share"), "Thumbs.db")
	// 模拟挂载在卷内的其他文件系统，必须跳过
	nested := writeFile(t, filepath.Join(vol, "remote"), "Thumbs.db")

	junk := Junk{Layout: Layout{Volumes: []string{vol}}}
	rep := &model.JunkReport{}
	mounts := map[string]struct{}{
		vol:                          {},
		filepath.Join(vol, "remote"): {},
	}
	if err := junk.scanVolume(context.Background(), vol, mounts, rep); err != nil {
		t.Fatalf("scanVolume 失败: %v", err)
	}
	if len(rep.Entries) != 1 || rep.Entries[0].Path != shared {
		t.Fatalf("条目异常: %+v", rep.Entries)
	}
	if nested == shared {
		t.Fatalf("测试路径构造异常")
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
}

func writeFile(t *testing.T, dir, name string) string {
	t.Helper()
	mustMkdir(t, dir)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("junk"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	return path
}
