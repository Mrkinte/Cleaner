package quarantine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// payloadDirName 是放在各存储空间根部的隔离负载目录名。
const payloadDirName = ".cleaner-quarantine"

// Mover 执行隔离区的文件系统操作，不持有批次状态。
// 本地实现直接操作文件，远程实现把请求转给特权进程。
type Mover interface {
	Plan(ctx context.Context, batchID string, targets []Target) ([]Entry, []Problem, error)
	Move(ctx context.Context, entries []Entry, onEntry func(index int, entry Entry) error) error
	Restore(ctx context.Context, entries []Entry, onEntry func(index int, entry Entry) error) error
	Purge(ctx context.Context, entries []Entry, onEntry func(index int, entry Entry) error) error
}

// LocalMover 在当前进程内执行隔离区操作，需要目标目录的访问权限。
type LocalMover struct {
	Guard   Guard
	Payload string

	dataDev uint64
}

// NewLocalMover 构造本地执行器。dataDir 下的 payload 目录用于同设备目标。
func NewLocalMover(dataDir string, roots []string) (*LocalMover, error) {
	payload := filepath.Join(dataDir, "payload")
	if err := os.MkdirAll(payload, 0o750); err != nil {
		return nil, fmt.Errorf("创建隔离目录失败: %w", err)
	}
	dev, err := deviceOf(payload)
	if err != nil {
		return nil, err
	}
	return &LocalMover{
		Guard:   Guard{Roots: roots},
		Payload: payload,
		dataDev: dev,
	}, nil
}

// Plan 校验目标并计算隔离落点，此阶段不触碰任何文件。
func (m *LocalMover) Plan(_ context.Context, batchID string, targets []Target) ([]Entry, []Problem, error) {
	if !validBatchID(batchID) {
		return nil, nil, errors.New("批次 ID 非法")
	}

	entries := make([]Entry, 0, len(targets))
	problems := make([]Problem, 0)
	seen := make(map[string]struct{}, len(targets))
	seq := 0

	for _, t := range targets {
		if _, dup := seen[t.Path]; dup {
			continue
		}
		seen[t.Path] = struct{}{}

		if err := m.Guard.Validate(t.Path); err != nil {
			problems = append(problems, Problem{Path: t.Path, Reason: err.Error()})
			continue
		}

		seq++
		id := fmt.Sprintf("%02d-%s", seq, sanitize(t.AppName))
		entries = append(entries, Entry{
			ID:           id,
			AppName:      t.AppName,
			Category:     t.Category,
			Volume:       t.Volume,
			OriginalPath: filepath.Clean(t.Path),
			StoredPath:   filepath.Join(m.payloadRootFor(t.Path), batchID, id),
			SizeBytes:    t.SizeBytes,
			Status:       EntryPending,
		})
	}
	return entries, problems, nil
}

// Move 逐个把待处理条目移入隔离区，每条处理完立即回调。
func (m *LocalMover) Move(ctx context.Context, entries []Entry, onEntry func(int, Entry) error) error {
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := entries[i]
		if entry.Status == EntryPending {
			if err := m.move(&entry); err != nil {
				entry.Status = EntryFailed
				entry.Error = err.Error()
			} else {
				entry.Status = EntryMoved
				entry.Error = ""
				entry.MovedAt = time.Now()
			}
		}
		if err := onEntry(i, entry); err != nil {
			return err
		}
	}
	return nil
}

// Restore 把仍处于隔离状态的条目还原回原始位置。
// 原始路径已被占用时跳过该条并记录原因，不会覆盖现有数据。
func (m *LocalMover) Restore(ctx context.Context, entries []Entry, onEntry func(int, Entry) error) error {
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := entries[i]
		if entry.Status == EntryMoved {
			m.restore(&entry)
		}
		if err := onEntry(i, entry); err != nil {
			return err
		}
	}
	return nil
}

// Purge 释放隔离负载，不可恢复。
func (m *LocalMover) Purge(ctx context.Context, entries []Entry, onEntry func(int, Entry) error) error {
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := entries[i]
		if entry.Status == EntryMoved {
			if !m.validStored(entry.StoredPath) {
				entry.Error = "隔离区路径非法"
			} else if err := os.RemoveAll(filepath.Dir(entry.StoredPath)); err != nil {
				entry.Error = err.Error()
			} else {
				entry.Status = EntryPurged
				entry.Error = ""
			}
		}
		if err := onEntry(i, entry); err != nil {
			return err
		}
	}
	return nil
}

func (m *LocalMover) move(entry *Entry) error {
	if !m.validStored(entry.StoredPath) {
		return errors.New("隔离区路径非法")
	}
	if err := m.Guard.Validate(entry.OriginalPath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(entry.StoredPath), 0o750); err != nil {
		return fmt.Errorf("创建隔离目录失败: %w", err)
	}
	if _, err := os.Lstat(entry.StoredPath); err == nil {
		return errors.New("隔离区目标已存在，疑似重复执行")
	}
	if err := os.Rename(entry.OriginalPath, entry.StoredPath); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			return errors.New("源目录与隔离区不在同一设备，无法原子移动")
		}
		return err
	}
	return nil
}

func (m *LocalMover) restore(entry *Entry) {
	if !m.validStored(entry.StoredPath) {
		entry.Error = "隔离区路径非法"
		return
	}
	if err := m.Guard.Check(entry.OriginalPath); err != nil {
		entry.Error = err.Error()
		return
	}
	if _, err := os.Lstat(entry.OriginalPath); err == nil {
		entry.Error = "原始路径已被占用，跳过还原"
		return
	}
	if err := os.MkdirAll(filepath.Dir(entry.OriginalPath), 0o750); err != nil {
		entry.Error = err.Error()
		return
	}
	if err := os.Rename(entry.StoredPath, entry.OriginalPath); err != nil {
		entry.Error = err.Error()
		return
	}
	entry.Status = EntryRestored
	entry.Error = ""
	_ = os.Remove(filepath.Dir(entry.StoredPath))
}

// validStored 校验存放路径位于某个隔离负载根之下，结构为 <root>/<批次>/<条目>。
func (m *LocalMover) validStored(path string) bool {
	if hasParentSegment(path) {
		return false
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return false
	}
	batchDir := filepath.Dir(clean)
	root := filepath.Dir(batchDir)
	if batchDir == clean || root == batchDir {
		return false
	}
	if root == m.Payload {
		return true
	}
	return filepath.Base(root) == payloadDirName
}

func hasParentSegment(path string) bool {
	for _, segment := range strings.Split(path, string(os.PathSeparator)) {
		if segment == ".." {
			return true
		}
	}
	return false
}

// payloadRootFor 优先选择与目标同设备的隔离目录，避免 rename 跨设备。
// 无法判定挂载点时回退到数据目录，由 move 处理可能的 EXDEV。
func (m *LocalMover) payloadRootFor(path string) string {
	if dev, err := deviceOf(path); err == nil && dev == m.dataDev {
		return m.Payload
	}
	mount := mountPointOf(path)
	if mount == "" {
		return m.Payload
	}
	return filepath.Join(mount, payloadDirName)
}

func deviceOf(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("无法获取设备号")
	}
	return uint64(st.Dev), nil
}

// mountPointOf 向上回溯到设备切换的那一层，即挂载点。
func mountPointOf(path string) string {
	dev, err := deviceOf(path)
	if err != nil {
		return ""
	}
	cur := filepath.Clean(path)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		pdev, err := deviceOf(parent)
		if err != nil || pdev != dev {
			return cur
		}
		cur = parent
	}
}

func sanitize(name string) string {
	if name == "" {
		return "item"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "item"
	}
	return out
}
