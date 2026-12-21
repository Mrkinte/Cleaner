package privsep

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/quarantine"
)

// stubEngine 仅实现测试用到的方法，其余方法由 nil 接口占位。
type stubEngine struct {
	Engine
}

func (s stubEngine) Plan(_ context.Context, batchID string, targets []quarantine.Target) ([]quarantine.Entry, []quarantine.Problem, error) {
	entries := make([]quarantine.Entry, 0, len(targets))
	for _, target := range targets {
		entries = append(entries, quarantine.Entry{
			ID:           "01-test",
			AppName:      target.AppName,
			OriginalPath: target.Path,
			StoredPath:   filepath.Join("/payload", batchID, "01-test"),
			SizeBytes:    target.SizeBytes,
			Status:       quarantine.EntryPending,
		})
	}
	return entries, []quarantine.Problem{{Path: "/bad", Reason: "测试拒绝"}}, nil
}

func (s stubEngine) Move(_ context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	for i, entry := range entries {
		entry.Status = quarantine.EntryMoved
		if err := onEntry(i, entry); err != nil {
			return err
		}
	}
	return nil
}

func TestClientServerRoundTrip(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "helper.sock")
	listener, err := Listen(socket, "")
	if err != nil {
		t.Fatalf("创建 socket 失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = (&Server{Engine: stubEngine{}}).Serve(ctx, listener) }()

	client := NewClient(socket)
	entries, problems, err := client.Plan(ctx, "q-1", []quarantine.Target{{Path: "/vol1/@appdata/app-a", AppName: "app-a"}})
	if err != nil {
		t.Fatalf("Plan 失败: %v", err)
	}
	if len(entries) != 1 || entries[0].OriginalPath != "/vol1/@appdata/app-a" {
		t.Fatalf("条目不符合预期: %+v", entries)
	}
	if len(problems) != 1 || problems[0].Path != "/bad" {
		t.Fatalf("问题列表不符合预期: %+v", problems)
	}

	var streamed []quarantine.Entry
	if err := client.Move(ctx, entries, func(_ int, entry quarantine.Entry) error {
		streamed = append(streamed, entry)
		return nil
	}); err != nil {
		t.Fatalf("Move 失败: %v", err)
	}
	if len(streamed) != 1 || streamed[0].Status != quarantine.EntryMoved {
		t.Fatalf("逐条回传不符合预期: %+v", streamed)
	}
}

type trashStubEngine struct {
	Engine
	trash fnos.Trash
}

func (s trashStubEngine) TrashPurgePaths(ctx context.Context, paths []string, dryRun bool) (fnos.PurgeResult, error) {
	time.Sleep(20 * time.Millisecond)
	return s.trash.PurgePaths(ctx, paths, dryRun)
}

func TestClientRequestAtDecodeBufferBoundary(t *testing.T) {
	vol := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vol, "1000", ".@#local", "trash", "share"), 0o755); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(t.TempDir(), "helper.sock")
	listener, err := Listen(socket, "")
	if err != nil {
		t.Fatalf("创建 socket 失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine := trashStubEngine{trash: fnos.Trash{Layout: fnos.Layout{Volumes: []string{vol}}}}
	go func() { _ = (&Server{Engine: engine}).Serve(ctx, listener) }()

	// 请求 JSON 恰为 512 字节时，末尾换行残留在 socket 中
	path := "/" + strings.Repeat("a", 442)
	client := NewClient(socket)
	result, err := client.TrashPurgePaths(ctx, []string{path}, false)
	if err != nil {
		t.Fatalf("边界长度请求失败: %v", err)
	}
	if result.Failed != 1 {
		t.Fatalf("不在回收站内的路径应记为失败: %+v", result)
	}
}

func TestClientUnavailable(t *testing.T) {
	client := NewClient(filepath.Join(t.TempDir(), "missing.sock"))
	_, err := client.System(context.Background())
	if err == nil {
		t.Fatal("不存在的 socket 应返回错误")
	}
	if !errors.Is(err, ErrUnavailable) || ErrorCode(err) != CodeUnavailable {
		t.Fatalf("错误分类不符合预期: %v (%s)", err, ErrorCode(err))
	}
}
