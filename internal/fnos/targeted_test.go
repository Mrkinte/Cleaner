package fnos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
)

func newTargetedFixture(t *testing.T) (string, Targeted) {
	t.Helper()
	vol := t.TempDir()
	root := filepath.Join(vol, "1000", "share")
	mustWrite(t, filepath.Join(root, "a.log"), string(make([]byte, 100)))
	mustWrite(t, filepath.Join(root, "b.tmp"), string(make([]byte, 500)))
	mustWrite(t, filepath.Join(root, "sub", "c.log"), string(make([]byte, 1000)))
	mustWrite(t, filepath.Join(root, "sub", "deep", "d.tmp"), string(make([]byte, 10)))
	mustWrite(t, filepath.Join(root, ".hidden.log"), string(make([]byte, 50)))
	mustWrite(t, filepath.Join(root, "node_modules", "e.log"), string(make([]byte, 20)))
	mustWrite(t, filepath.Join(root, "@appdata", "f.log"), string(make([]byte, 30)))
	mustWrite(t, filepath.Join(root, "old.log"), string(make([]byte, 200)))
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(root, "old.log"), old, old); err != nil {
		t.Fatal(err)
	}
	return root, Targeted{Layout: Layout{Volumes: []string{vol}}}
}

func scanNames(t *testing.T, targeted Targeted, query model.TargetedQuery) ([]string, *model.TargetedReport) {
	t.Helper()
	report, err := targeted.Scan(context.Background(), query, nil)
	if err != nil {
		t.Fatalf("Scan 失败: %v", err)
	}
	names := make([]string, 0, len(report.Entries))
	for _, entry := range report.Entries {
		names = append(names, entry.Name)
	}
	return names, report
}

func TestTargetedScanFilters(t *testing.T) {
	root, targeted := newTargetedFixture(t)
	names, report := scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"*.LOG"},
		Excludes:   []string{"node_modules"},
		Target:     model.TargetedTargetFile,
		SkipHidden: true,
	})
	want := map[string]bool{"a.log": true, "c.log": true, "old.log": true}
	if len(names) != len(want) {
		t.Fatalf("条目 = %v, want %v", names, want)
	}
	for _, name := range names {
		if !want[name] {
			t.Fatalf("意外条目 %q", name)
		}
	}
	if report.TotalBytes != 1300 {
		t.Fatalf("TotalBytes = %d, want 1300", report.TotalBytes)
	}

	names, _ = scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"*.log"},
		Excludes:   []string{"node_modules"},
		Target:     model.TargetedTargetFile,
		MinSize:    500,
		SkipHidden: true,
	})
	if len(names) != 1 || names[0] != "c.log" {
		t.Fatalf("大小筛选结果 = %v", names)
	}

	names, _ = scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"*.log"},
		Excludes:   []string{"node_modules"},
		Target:     model.TargetedTargetFile,
		MaxDepth:   1,
		SkipHidden: true,
	})
	if len(names) != 2 {
		t.Fatalf("深度筛选结果 = %v", names)
	}

	names, _ = scanNames(t, targeted, model.TargetedQuery{
		Root:         root,
		Patterns:     []string{"*.log"},
		Excludes:     []string{"node_modules"},
		Target:       model.TargetedTargetFile,
		ModifiedFrom: time.Date(2021, 1, 1, 0, 0, 0, 0, time.Local).UnixMilli(),
		SkipHidden:   true,
	})
	for _, name := range names {
		if name == "old.log" {
			t.Fatalf("修改日期筛选未生效: %v", names)
		}
	}
	if len(names) != 2 {
		t.Fatalf("修改日期筛选结果 = %v", names)
	}

	names, _ = scanNames(t, targeted, model.TargetedQuery{
		Root:        root,
		Patterns:    []string{"*.log"},
		Excludes:    []string{"node_modules"},
		Target:      model.TargetedTargetFile,
		CreatedFrom: time.Now().Add(time.Hour).UnixMilli(),
		SkipHidden:  true,
	})
	if len(names) != 0 {
		t.Fatalf("创建日期筛选未生效: %v", names)
	}
}

func TestTargetedScanContainsMatch(t *testing.T) {
	root, targeted := newTargetedFixture(t)
	names, _ := scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"LOG"},
		Excludes:   []string{"node_MODULES", "old"},
		Target:     model.TargetedTargetFile,
		SkipHidden: true,
	})
	want := map[string]bool{"a.log": true, "c.log": true}
	if len(names) != len(want) {
		t.Fatalf("子串匹配结果 = %v, want %v", names, want)
	}
	for _, name := range names {
		if !want[name] {
			t.Fatalf("意外条目 %q", name)
		}
	}
}

func TestTargetedScanSkipHiddenToggle(t *testing.T) {
	root, targeted := newTargetedFixture(t)
	names, _ := scanNames(t, targeted, model.TargetedQuery{
		Root:     root,
		Patterns: []string{".hidden.log"},
		Target:   model.TargetedTargetFile,
	})
	if len(names) != 1 || names[0] != ".hidden.log" {
		t.Fatalf("SkipHidden=false 结果 = %v", names)
	}
}

func TestTargetedScanDirectoryMatchSuppressesDescendants(t *testing.T) {
	root, targeted := newTargetedFixture(t)
	names, report := scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"sub"},
		Target:     model.TargetedTargetDir,
		SkipHidden: true,
	})
	if len(names) != 1 || names[0] != "sub" || !report.Entries[0].IsDir {
		t.Fatalf("目录匹配结果 = %+v", report.Entries)
	}
	if report.Entries[0].SizeBytes != 1010 || report.TotalBytes != 1010 {
		t.Fatalf("目录大小 = %d / %d", report.Entries[0].SizeBytes, report.TotalBytes)
	}

	names, report = scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"sub"},
		Target:     model.TargetedTargetDir,
		MaxDepth:   1,
		SkipHidden: true,
	})
	if len(names) != 1 || names[0] != "sub" || report.Entries[0].SizeBytes != 1010 {
		t.Fatalf("深度边界目录结果 = %+v", report.Entries)
	}

	names, _ = scanNames(t, targeted, model.TargetedQuery{
		Root:       root,
		Patterns:   []string{"deep"},
		Excludes:   []string{"sub"},
		Target:     model.TargetedTargetDir,
		SkipHidden: true,
	})
	if len(names) != 0 {
		t.Fatalf("排除目录未生效: %v", names)
	}
}

func TestTargetedScanValidation(t *testing.T) {
	root, targeted := newTargetedFixture(t)
	outside := t.TempDir()
	cases := []model.TargetedQuery{
		{Root: ""},
		{Root: outside},
		{Root: filepath.Join(root, "a.log")},
		{Root: root, MinSize: 10, MaxSize: 5},
		{Root: root, Patterns: []string{"["}},
		{Root: root, Target: "other"},
	}
	for i, query := range cases {
		_, err := targeted.Scan(context.Background(), query, nil)
		var invalid *model.InvalidError
		if !errors.As(err, &invalid) {
			t.Errorf("case %d 应返回 InvalidError, err = %v", i, err)
		}
	}
}

func TestMoveToTrashManyContinuesOnFailure(t *testing.T) {
	vol := t.TempDir()
	userRoot := filepath.Join(vol, "1000")
	okPath := filepath.Join(userRoot, "Share", "a.txt")
	mustWrite(t, okPath, "hello")
	trash := Trash{Layout: Layout{Volumes: []string{vol}}}

	result := trash.MoveToTrashMany(context.Background(), []string{okPath, vol})
	if len(result.Moved) != 1 || result.Moved[0] != okPath {
		t.Fatalf("Moved = %v", result.Moved)
	}
	if len(result.Failed) != 1 || result.Failed[0].Path != vol {
		t.Fatalf("Failed = %v", result.Failed)
	}
}
