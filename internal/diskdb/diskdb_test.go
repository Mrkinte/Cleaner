package diskdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "disk.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func writeTestFile(t *testing.T, dir, name string, size int) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	return path
}

func buildVol(t *testing.T) string {
	t.Helper()
	vol := filepath.Join(t.TempDir(), "vol1")
	writeTestFile(t, filepath.Join(vol, "a"), "f1", 100)
	writeTestFile(t, filepath.Join(vol, "a", "sub"), "f2", 50)
	writeTestFile(t, filepath.Join(vol, "b"), "big", 1000)
	if err := os.MkdirAll(filepath.Join(vol, "empty"), 0o755); err != nil {
		t.Fatalf("创建空目录失败: %v", err)
	}
	return vol
}

func scanTree(t *testing.T, db *DB, vol, root string) *model.DiskReport {
	t.Helper()
	disk := fnos.Disk{Layout: fnos.Layout{Volumes: []string{vol}}}
	rep, err := db.Scan(context.Background(), disk, root, nil)
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	return rep
}

func childNames(node model.DiskNode) []string {
	names := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		names = append(names, child.Name)
	}
	return names
}

func TestScanQueriesAndOverview(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)

	rep := scanTree(t, db, vol, "")
	if rep.TotalBytes != 1150 || rep.TotalCount != 7 {
		t.Fatalf("汇总 = (%d, %d), want (1150, 7)", rep.TotalBytes, rep.TotalCount)
	}
	if len(rep.Roots) != 1 {
		t.Fatalf("Roots 数量 = %d, want 1", len(rep.Roots))
	}
	root := rep.Roots[0]
	if root.Name != "vol1" || root.Path != vol {
		t.Fatalf("根节点 = %+v", root)
	}
	names := childNames(root)
	if len(names) != 2 || names[0] != "b" || names[1] != "a" {
		t.Fatalf("根子项顺序 = %v", names)
	}
	if root.Children[1].ItemCount != 3 {
		t.Fatalf("a 的 ItemCount = %d, want 3", root.Children[1].ItemCount)
	}

	overview, err := db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if !overview.Scanned || overview.Snapshot == nil {
		t.Fatalf("Overview 未标记为已扫描: %+v", overview)
	}
	if overview.Snapshot.TotalBytes != 1150 || overview.DBSizeBytes <= 0 {
		t.Fatalf("Overview 统计异常: %+v", overview)
	}
	if overview.Report == nil || len(overview.Report.Roots) != 1 {
		t.Fatalf("Overview 报告异常: %+v", overview.Report)
	}

	win, err := db.Window(vol, fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Window 失败: %v", err)
	}
	a := win.Children[1]
	if len(a.Children) != 2 {
		t.Fatalf("a 的子项数 = %d, want 2", len(a.Children))
	}
	var sub model.DiskNode
	for _, child := range a.Children {
		if child.Name == "sub" {
			sub = child
		}
	}
	if len(sub.Children) != 1 || sub.Children[0].Name != "f2" {
		t.Fatalf("第三层子项 = %+v", sub.Children)
	}

	page, err := db.Children(model.DiskChildrenQuery{Path: vol, Sort: "size", Desc: true, Limit: 2})
	if err != nil {
		t.Fatalf("Children 失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 || page.Items[0].Name != "b" || page.Items[1].Name != "a" {
		t.Fatalf("分页结果 = %+v", page)
	}
	page, err = db.Children(model.DiskChildrenQuery{Path: vol, Sort: "size", Desc: true, Offset: 2, Limit: 2})
	if err != nil {
		t.Fatalf("Children 第二页失败: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Name != "empty" {
		t.Fatalf("第二页 = %+v", page.Items)
	}

	page, err = db.Children(model.DiskChildrenQuery{Path: "", Sort: "name", Desc: false, Limit: 10})
	if err != nil {
		t.Fatalf("虚拟根 Children 失败: %v", err)
	}
	if page.Parent.SizeBytes != 1150 || len(page.Items) != 1 || page.Items[0].Name != "vol1" {
		t.Fatalf("虚拟根分页 = %+v", page)
	}
}

func TestIncrementalScanUpdatesAndDeletes(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	writeTestFile(t, filepath.Join(vol, "a"), "f3", 30)
	if err := os.Remove(filepath.Join(vol, "b", "big")); err != nil {
		t.Fatalf("删除文件失败: %v", err)
	}
	writeTestFile(t, filepath.Join(vol, "c"), "newfile", 70)
	if err := os.Remove(filepath.Join(vol, "empty")); err != nil {
		t.Fatalf("删除目录失败: %v", err)
	}

	rep := scanTree(t, db, vol, "")
	if rep.TotalBytes != 250 || rep.TotalCount != 8 {
		t.Fatalf("增量后汇总 = (%d, %d), want (250, 8)", rep.TotalBytes, rep.TotalCount)
	}

	win, err := db.Window(vol, fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Window 失败: %v", err)
	}
	byName := map[string]model.DiskNode{}
	for _, child := range win.Children {
		byName[child.Name] = child
	}
	if _, ok := byName["b"]; ok {
		t.Fatal("零大小目录不应进入图表窗口")
	}
	if byName["a"].SizeBytes != 180 {
		t.Fatalf("a 大小 = %d, want 180", byName["a"].SizeBytes)
	}
	if byName["c"].SizeBytes != 70 {
		t.Fatalf("c 大小 = %d, want 70", byName["c"].SizeBytes)
	}

	page, err := db.Children(model.DiskChildrenQuery{Path: vol, Sort: "name", Desc: false, Limit: 10})
	if err != nil {
		t.Fatalf("Children 失败: %v", err)
	}
	if page.Total != 3 {
		t.Fatalf("根子项数 = %d, want 3", page.Total)
	}
	for _, item := range page.Items {
		if item.Name == "empty" {
			t.Fatal("已删除目录 empty 未清理")
		}
		if item.Name == "b" && (item.SizeBytes != 0 || item.ItemCount != 0) {
			t.Fatalf("b 应为空: %+v", item)
		}
	}

	page, err = db.Children(model.DiskChildrenQuery{Path: filepath.Join(vol, "b"), Sort: "size", Desc: true})
	if err != nil {
		t.Fatalf("Children 失败: %v", err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("已删除子项仍存在: %+v", page.Items)
	}

	var snapshots int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM disk_snapshots WHERE status = 'completed'`).Scan(&snapshots); err != nil {
		t.Fatalf("查询快照失败: %v", err)
	}
	if snapshots != 2 {
		t.Fatalf("完成快照数 = %d, want 2", snapshots)
	}
}

func TestPartialScanUpdatesAncestors(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	writeTestFile(t, filepath.Join(vol, "a", "sub"), "f3", 200)
	subdir := filepath.Join(vol, "a")
	rep := scanTree(t, db, vol, subdir)
	if len(rep.Roots) != 1 || rep.Roots[0].Path != subdir {
		t.Fatalf("部分扫描根 = %+v", rep.Roots)
	}
	if rep.Roots[0].SizeBytes != 350 || rep.Roots[0].ItemCount != 4 {
		t.Fatalf("部分扫描根聚合 = %+v", rep.Roots[0])
	}

	overview, err := db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if overview.Snapshot.TotalBytes != 1350 {
		t.Fatalf("总大小 = %d, want 1350", overview.Snapshot.TotalBytes)
	}
	win, err := db.Window(vol, fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Window 失败: %v", err)
	}
	if win.SizeBytes != 1350 {
		t.Fatalf("根窗口大小 = %d, want 1350", win.SizeBytes)
	}
	if win.Children[1].SizeBytes != 350 {
		t.Fatalf("a 大小未更新: %+v", win.Children[1])
	}
	// 其他分支不受影响。
	if win.Children[0].Name != "b" || win.Children[0].SizeBytes != 1000 {
		t.Fatalf("其他分支被修改: %+v", win.Children[0])
	}

	// 更深层子目录刷新应逐级更新所有祖先。
	writeTestFile(t, filepath.Join(vol, "a", "sub"), "f4", 40)
	scanTree(t, db, vol, filepath.Join(vol, "a", "sub"))
	overview, err = db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if overview.Snapshot.TotalBytes != 1390 {
		t.Fatalf("深层刷新后总大小 = %d, want 1390", overview.Snapshot.TotalBytes)
	}
	win, err = db.Window(vol, fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Window 失败: %v", err)
	}
	if win.SizeBytes != 1390 || win.Children[1].SizeBytes != 390 {
		t.Fatalf("祖先聚合未更新: root=%d a=%d", win.SizeBytes, win.Children[1].SizeBytes)
	}
}

func TestOverviewReadableDuringScan(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	writeTestFile(t, filepath.Join(vol, "a"), "f3", 30)
	disk := fnos.Disk{Layout: fnos.Layout{Volumes: []string{vol}}}
	blocked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := db.Scan(context.Background(), disk, "", func(_ int, message string) {
			if strings.Contains(message, "（1/3）") {
				close(blocked)
				<-release
			}
		})
		done <- err
	}()

	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("扫描未进入预期进度")
	}

	type result struct {
		overview model.DiskOverview
		err      error
	}
	read := make(chan result, 1)
	go func() {
		overview, err := db.Overview(fnos.DiskWindowDepth)
		read <- result{overview: overview, err: err}
	}()
	select {
	case res := <-read:
		if res.err != nil {
			t.Fatalf("扫描期间 Overview 失败: %v", res.err)
		}
		if res.overview.Snapshot == nil || res.overview.Snapshot.TotalBytes != 1150 {
			t.Fatalf("扫描期间应读到旧的完整数据: %+v", res.overview.Snapshot)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("扫描期间读取被阻塞")
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	overview, err := db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if overview.Snapshot.TotalBytes != 1180 {
		t.Fatalf("扫描完成后总大小 = %d, want 1180", overview.Snapshot.TotalBytes)
	}
}

func TestCanceledScanKeepsExistingData(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	disk := fnos.Disk{Layout: fnos.Layout{Volumes: []string{vol}}}
	if _, err := db.Scan(ctx, disk, "", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	overview, err := db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if overview.Snapshot == nil || overview.Snapshot.TotalBytes != 1150 {
		t.Fatalf("取消扫描破坏了已有数据: %+v", overview.Snapshot)
	}
}

func TestWindowAngleThreshold(t *testing.T) {
	vol := filepath.Join(t.TempDir(), "vol1")
	writeTestFile(t, vol, "big", 100000)
	writeTestFile(t, filepath.Join(vol, "dir"), "m1", 1000)
	writeTestFile(t, vol, "small", 100)
	writeTestFile(t, vol, "tiny", 1)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	// 根大小 101101，阈值约为 482.7 字节，small 与 tiny 小于阈值不进入窗口。
	win, err := db.Window(vol, fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Window 失败: %v", err)
	}
	if len(win.Children) != 2 || win.Children[0].Name != "big" || win.Children[1].Name != "dir" {
		t.Fatalf("角度过滤后子项 = %+v", win.Children)
	}
	if len(win.Children[1].Children) != 1 || win.Children[1].Children[0].Name != "m1" {
		t.Fatalf("可见目录应继续展开: %+v", win.Children[1])
	}
}

func TestTypesAndTypeFiles(t *testing.T) {
	vol := filepath.Join(t.TempDir(), "vol1")
	writeTestFile(t, filepath.Join(vol, "pics"), "photo.JPG", 100)
	writeTestFile(t, filepath.Join(vol, "pics"), "banner.png", 50)
	writeTestFile(t, filepath.Join(vol, "videos"), "clip.mp4", 300)
	writeTestFile(t, filepath.Join(vol, "docs"), "readme.pdf", 80)
	writeTestFile(t, vol, "bundle.zip", 200)
	writeTestFile(t, vol, "noext", 10)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	rep, err := db.Types(vol)
	if err != nil {
		t.Fatalf("Types 失败: %v", err)
	}
	if rep.TotalBytes != 740 || rep.TotalCount != 6 {
		t.Fatalf("类型汇总 = (%d, %d), want (740, 6)", rep.TotalBytes, rep.TotalCount)
	}
	wantCategories := []string{"video", "archive", "image", "document", "other"}
	if len(rep.Types) != len(wantCategories) {
		t.Fatalf("类型数量 = %d, want %d: %+v", len(rep.Types), len(wantCategories), rep.Types)
	}
	for i, category := range wantCategories {
		if rep.Types[i].Category != category {
			t.Fatalf("第 %d 个类型 = %s, want %s", i, rep.Types[i].Category, category)
		}
	}

	pics, err := db.Types(filepath.Join(vol, "pics"))
	if err != nil {
		t.Fatalf("Types 子目录失败: %v", err)
	}
	if pics.TotalBytes != 150 || pics.TotalCount != 2 || len(pics.Types) != 1 || pics.Types[0].Category != "image" {
		t.Fatalf("图片目录统计 = %+v", pics)
	}

	all, err := db.Types("")
	if err != nil {
		t.Fatalf("Types 全量失败: %v", err)
	}
	if all.TotalBytes != 740 || all.TotalCount != 6 {
		t.Fatalf("全量统计 = (%d, %d), want (740, 6)", all.TotalBytes, all.TotalCount)
	}

	page, err := db.TypeFiles(model.DiskTypeFilesQuery{Path: vol, Category: "image", Limit: 1})
	if err != nil {
		t.Fatalf("TypeFiles 失败: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].Name != "photo.JPG" {
		t.Fatalf("图片首页 = %+v", page)
	}
	page, err = db.TypeFiles(model.DiskTypeFilesQuery{Path: vol, Category: "image", Offset: 1, Limit: 1})
	if err != nil {
		t.Fatalf("TypeFiles 第二页失败: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].Name != "banner.png" {
		t.Fatalf("图片第二页 = %+v", page)
	}

	if _, err := db.TypeFiles(model.DiskTypeFilesQuery{Path: vol, Category: ""}); err == nil {
		t.Fatal("缺少类型应报错")
	}
	if _, err := db.Types(filepath.Join(vol, "missing")); err == nil {
		t.Fatal("不存在的路径应报错")
	}
}

func TestCategoriesCustomization(t *testing.T) {
	vol := filepath.Join(t.TempDir(), "vol1")
	writeTestFile(t, vol, "photo.jpg", 100)
	writeTestFile(t, vol, "design.ai", 50)
	writeTestFile(t, vol, "archive.tar.gz", 70)
	writeTestFile(t, vol, "notes.txt", 20)
	writeTestFile(t, vol, "noext", 10)
	db := openTestDB(t)

	cats, err := db.Categories()
	if err != nil {
		t.Fatalf("Categories 失败: %v", err)
	}
	if len(cats.Categories) != 7 {
		t.Fatalf("默认分类数 = %d, want 7", len(cats.Categories))
	}
	for _, cat := range cats.Categories {
		if cat.Key == "font" || cat.Name == "字体" {
			t.Fatal("不应再生成默认字体分类")
		}
	}
	scanTree(t, db, vol, "")

	edited := cats.Categories
	for i := range edited {
		switch edited[i].Key {
		case "image":
			edited[i].Name = "照片"
			edited[i].Exts = []string{"jpg"}
			edited[i].Color = "#112233"
		case "archive":
			edited[i].Exts = []string{"gz"}
		}
	}
	edited = append(edited, model.DiskCategory{
		Name:  "设计稿",
		Exts:  []string{"ai", "tar.gz", ".AI"},
		Color: "#123456",
	})
	saved, err := db.SaveCategories(edited)
	if err != nil {
		t.Fatalf("SaveCategories 失败: %v", err)
	}
	if len(saved.Categories) != 8 {
		t.Fatalf("保存后分类数 = %d, want 8", len(saved.Categories))
	}
	var customKey string
	for _, cat := range saved.Categories {
		if cat.Name == "设计稿" {
			customKey = cat.Key
			if cat.Color != "#123456" {
				t.Fatalf("自定义分类颜色 = %s, want #123456", cat.Color)
			}
			if len(cat.Exts) != 2 {
				t.Fatalf("后缀归一化结果 = %v", cat.Exts)
			}
		}
		if cat.Name == "照片" && cat.Color != "#112233" {
			t.Fatalf("分类颜色 = %s, want #112233", cat.Color)
		}
	}
	if customKey == "" {
		t.Fatal("自定义分类未生成 key")
	}

	rep, err := db.Types(vol)
	if err != nil {
		t.Fatalf("Types 失败: %v", err)
	}
	byCategory := map[string]model.DiskTypeStat{}
	for _, item := range rep.Types {
		byCategory[item.Category] = item
	}
	if rep.TotalBytes != 250 || rep.TotalCount != 5 {
		t.Fatalf("重算后汇总 = (%d, %d), want (250, 5)", rep.TotalBytes, rep.TotalCount)
	}
	if byCategory[customKey].SizeBytes != 120 || byCategory[customKey].Count != 2 {
		t.Fatalf("自定义分类统计 = %+v", byCategory[customKey])
	}
	if byCategory["image"].SizeBytes != 100 || byCategory["image"].Count != 1 {
		t.Fatalf("图片分类统计 = %+v", byCategory["image"])
	}
	if byCategory["other"].SizeBytes != 10 || byCategory["other"].Count != 1 {
		t.Fatalf("其他分类统计 = %+v", byCategory["other"])
	}

	files, err := db.TypeFiles(model.DiskTypeFilesQuery{Path: vol, Category: customKey})
	if err != nil {
		t.Fatalf("TypeFiles 失败: %v", err)
	}
	if files.Total != 2 || len(files.Items) != 2 || files.Items[0].Name != "archive.tar.gz" {
		t.Fatalf("自定义分类文件 = %+v", files)
	}

	conflict := append([]model.DiskCategory(nil), saved.Categories...)
	for i := range conflict {
		if conflict[i].Key == "document" {
			conflict[i].Exts = append(conflict[i].Exts, "jpg")
		}
	}
	var invalidErr *model.InvalidError
	if _, err := db.SaveCategories(conflict); !errors.As(err, &invalidErr) {
		t.Fatalf("重复后缀应返回校验错误: %v", err)
	}
	if _, err := db.SaveCategories([]model.DiskCategory{{Key: "other", Name: "其他2"}}); !errors.As(err, &invalidErr) {
		t.Fatalf("保留标识应返回校验错误: %v", err)
	}
	if _, err := db.SaveCategories([]model.DiskCategory{{Key: "x", Name: ""}}); !errors.As(err, &invalidErr) {
		t.Fatalf("空名称应返回校验错误: %v", err)
	}
	if _, err := db.SaveCategories([]model.DiskCategory{{Key: "x", Name: "A"}, {Key: "y", Name: "A"}}); !errors.As(err, &invalidErr) {
		t.Fatalf("重复名称应返回校验错误: %v", err)
	}
	if _, err := db.SaveCategories([]model.DiskCategory{{Key: "x", Name: "A", Color: "red"}}); !errors.As(err, &invalidErr) {
		t.Fatalf("无效颜色应返回校验错误: %v", err)
	}

	if err := db.Clear(); err != nil {
		t.Fatalf("Clear 失败: %v", err)
	}
	kept, err := db.Categories()
	if err != nil {
		t.Fatalf("Clear 后读取分类失败: %v", err)
	}
	if len(kept.Categories) != 8 {
		t.Fatalf("Clear 后分类数 = %d, want 8", len(kept.Categories))
	}

	dbPath := db.path
	if err := db.Close(); err != nil {
		t.Fatalf("关闭数据库失败: %v", err)
	}
	reopened, err := Open(dbPath)
	if err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	defer reopened.Close()
	persisted, err := reopened.Categories()
	if err != nil {
		t.Fatalf("重新打开读取分类失败: %v", err)
	}
	if len(persisted.Categories) != 8 {
		t.Fatalf("重启后分类数 = %d, want 8", len(persisted.Categories))
	}
}

func TestSchemaMismatchRebuilds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "disk.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("打开旧库失败: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatalf("写入旧版本失败: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("关闭旧库失败: %v", err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("重建打开失败: %v", err)
	}
	defer db.Close()
	var version int
	if err := db.sql.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("读取版本失败: %v", err)
	}
	if version != schemaVersion {
		t.Fatalf("重建后版本 = %d, want %d", version, schemaVersion)
	}
	cats, err := db.Categories()
	if err != nil || len(cats.Categories) != 7 {
		t.Fatalf("重建后分类 = %v, err = %v", cats.Categories, err)
	}
}

func TestChildrenPagination(t *testing.T) {
	vol := filepath.Join(t.TempDir(), "vol1")
	for i := 0; i < 120; i++ {
		writeTestFile(t, vol, fmt.Sprintf("f%03d", i), i+1)
	}
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	page, err := db.Children(model.DiskChildrenQuery{Path: vol, Sort: "size", Desc: true, Limit: 100})
	if err != nil {
		t.Fatalf("Children 失败: %v", err)
	}
	if page.Total != 120 || len(page.Items) != 100 || page.Items[0].Name != "f119" {
		t.Fatalf("首页 = total %d len %d first %s", page.Total, len(page.Items), page.Items[0].Name)
	}

	page, err = db.Children(model.DiskChildrenQuery{Path: vol, Sort: "size", Desc: true, Offset: 100, Limit: 100})
	if err != nil {
		t.Fatalf("Children 第二页失败: %v", err)
	}
	if len(page.Items) != 20 || page.Items[0].Name != "f019" || page.Items[19].Name != "f000" {
		t.Fatalf("第二页 = %d 项, 首 %s 尾 %s", len(page.Items), page.Items[0].Name, page.Items[len(page.Items)-1].Name)
	}
}

func TestClear(t *testing.T) {
	vol := buildVol(t)
	db := openTestDB(t)
	scanTree(t, db, vol, "")

	if err := db.Clear(); err != nil {
		t.Fatalf("Clear 失败: %v", err)
	}
	overview, err := db.Overview(fnos.DiskWindowDepth)
	if err != nil {
		t.Fatalf("Overview 失败: %v", err)
	}
	if overview.Scanned {
		t.Fatal("Clear 后应无扫描数据")
	}
	if _, err := db.Window(vol, fnos.DiskWindowDepth); err == nil {
		t.Fatal("Clear 后 Window 应返回错误")
	}

	rep := scanTree(t, db, vol, "")
	if rep.TotalBytes != 1150 {
		t.Fatalf("重建后总大小 = %d, want 1150", rep.TotalBytes)
	}
}
