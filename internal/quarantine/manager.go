package quarantine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// payloadDirName 是放在各存储空间根部的隔离负载目录名。
const payloadDirName = ".cleaner-quarantine"

// defaultRetention 在配置缺失或非法时使用。
const defaultRetention = 7 * 24 * time.Hour

// Target 是一个待隔离的目标。
type Target struct {
	Path      string
	AppName   string
	Category  string
	Volume    string
	SizeBytes int64
}

// Problem 描述某个目标被拒绝进入隔离流程的原因。
type Problem struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Manager 编排隔离、还原与释放。
type Manager struct {
	Store   Store
	Guard   Guard
	DataDir string
	Payload string
	// Retention 返回当前保留时长，每次使用时取值，支持配置热更新。
	Retention func() time.Duration

	dataDev uint64
	mu      sync.Mutex
}

// New 构造隔离管理器。dataDir 必须是可写目录，roots 是允许操作的受管根。
// retention 按需调用，允许配置在运行期变更。
func New(dataDir string, roots []string, retention func() time.Duration) (*Manager, error) {
	payload := filepath.Join(dataDir, "payload")
	if err := os.MkdirAll(payload, 0o750); err != nil {
		return nil, fmt.Errorf("创建隔离目录失败: %w", err)
	}
	dev, err := deviceOf(payload)
	if err != nil {
		return nil, err
	}

	return &Manager{
		Store:     Store{Dir: filepath.Join(dataDir, "batches")},
		Guard:     Guard{Roots: roots},
		DataDir:   dataDir,
		Payload:   payload,
		Retention: retention,
		dataDev:   dev,
	}, nil
}

// retention 返回当前保留时长，非法值回退到默认 7 天。
func (m *Manager) retention() time.Duration {
	if m.Retention == nil {
		return defaultRetention
	}
	if d := m.Retention(); d > 0 {
		return d
	}
	return defaultRetention
}

// Plan 校验目标并生成待执行的批次。此阶段不触碰任何文件。
func (m *Manager) Plan(targets []Target) (*Batch, []Problem) {
	now := time.Now()
	batch := &Batch{
		ID:        "q-" + now.Format("20060102-150405"),
		Status:    BatchActive,
		CreatedAt: now,
		UpdatedAt: now,
		ExpiresAt: now.Add(m.retention()),
		Entries:   make([]Entry, 0, len(targets)),
	}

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
		batch.Entries = append(batch.Entries, Entry{
			ID:           id,
			AppName:      t.AppName,
			Category:     t.Category,
			Volume:       t.Volume,
			OriginalPath: filepath.Clean(t.Path),
			StoredPath:   filepath.Join(m.payloadRootFor(t.Path), batch.ID, id),
			SizeBytes:    t.SizeBytes,
			Status:       EntryPending,
		})
	}

	if len(batch.Entries) == 0 {
		batch.Status = BatchFailed
	}
	return batch, problems
}

// Execute 逐个把目标移入隔离区。每一步都落盘，进程中断后可依据记录还原。
func (m *Manager) Execute(ctx context.Context, batch *Batch) error {
	if len(batch.Entries) == 0 {
		return errors.New("没有可执行的条目")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.Store.Save(batch); err != nil {
		return err
	}

	for i := range batch.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := &batch.Entries[i]
		if entry.Status != EntryPending {
			continue
		}

		if err := m.move(entry); err != nil {
			entry.Status = EntryFailed
			entry.Error = err.Error()
		} else {
			entry.Status = EntryMoved
			entry.MovedAt = time.Now()
		}
		if err := m.Store.Save(batch); err != nil {
			return err
		}
	}

	batch.Status = summarize(batch)
	return m.Store.Save(batch)
}

func (m *Manager) move(entry *Entry) error {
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

// Restore 把批次里所有仍处于隔离状态的条目还原回原始位置。
// 原始路径已被占用时跳过该条并记录原因，不会覆盖现有数据。
func (m *Manager) Restore(ctx context.Context, id string) (*Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, err := m.Store.Load(id)
	if err != nil {
		return nil, err
	}

	for i := range batch.Entries {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		entry := &batch.Entries[i]
		if entry.Status != EntryMoved {
			continue
		}

		if _, err := os.Lstat(entry.OriginalPath); err == nil {
			entry.Error = "原始路径已被占用，跳过还原"
			continue
		}
		if err := os.MkdirAll(filepath.Dir(entry.OriginalPath), 0o750); err != nil {
			entry.Error = err.Error()
			continue
		}
		if err := os.Rename(entry.StoredPath, entry.OriginalPath); err != nil {
			entry.Error = err.Error()
			continue
		}
		entry.Status = EntryRestored
		entry.Error = ""
	}

	m.pruneEmptyPayload(batch)

	if batch.RestorableCount() > 0 {
		batch.Status = BatchPartial
	} else {
		batch.Status = BatchRestored
	}
	return batch, m.Store.Save(batch)
}

// Purge 彻底释放批次占用的空间，不可恢复。
func (m *Manager) Purge(ctx context.Context, id string) (*Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, err := m.Store.Load(id)
	if err != nil {
		return nil, err
	}

	for i := range batch.Entries {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		entry := &batch.Entries[i]
		if entry.Status != EntryMoved && entry.Status != EntryFailed {
			continue
		}
		if entry.Status == EntryFailed {
			continue
		}
		if err := os.RemoveAll(filepath.Dir(entry.StoredPath)); err != nil {
			entry.Error = err.Error()
			continue
		}
		entry.Status = EntryPurged
	}

	batch.Status = BatchPurged
	return batch, m.Store.Save(batch)
}

// Expire 释放所有已过保留期的活跃批次。
func (m *Manager) Expire(ctx context.Context, now time.Time) ([]string, error) {
	batches, err := m.Store.List()
	if err != nil {
		return nil, err
	}
	var purged []string
	for _, b := range batches {
		if b.Status != BatchActive && b.Status != BatchPartial {
			continue
		}
		if now.Before(b.ExpiresAt) {
			continue
		}
		if _, err := m.Purge(ctx, b.ID); err != nil {
			continue
		}
		purged = append(purged, b.ID)
	}
	return purged, nil
}

// List 返回所有批次。
func (m *Manager) List() ([]*Batch, error) {
	return m.Store.List()
}

// Load 读取单个批次。
func (m *Manager) Load(id string) (*Batch, error) {
	return m.Store.Load(id)
}

// DeleteArchive 删除已结束批次的记录。
// 仍持有隔离负载的批次必须先还原或释放，避免记录消失后无法找回文件。
func (m *Manager) DeleteArchive(id string) error {
	batch, err := m.Store.Load(id)
	if err != nil {
		return err
	}
	if batch.Status == BatchActive || batch.Status == BatchPartial {
		return errors.New("该批次仍有隔离负载，请先还原或释放")
	}
	return m.Store.Delete(id)
}

// ClearResult 是一次历史记录清理的统计。
type ClearResult struct {
	Deleted int `json:"deleted"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// ClearArchives 删除所有已结束批次的记录。
// 仍持有隔离负载的批次（活跃/部分完成）会被跳过，必须先还原或释放。
func (m *Manager) ClearArchives() (ClearResult, error) {
	batches, err := m.Store.List()
	if err != nil {
		return ClearResult{}, err
	}

	var result ClearResult
	for _, batch := range batches {
		if batch.Status == BatchActive || batch.Status == BatchPartial {
			result.Skipped++
			continue
		}
		if err := m.Store.Delete(batch.ID); err != nil {
			result.Failed++
			continue
		}
		result.Deleted++
	}
	return result, nil
}

// payloadRootFor 按"同设备就近"决定隔离负载的落点，
// 保证 os.Rename 不会跨设备。数据目录与目标不同设备时，
// 退回到目标所在分区的挂载点，根分区落点为 /.cleaner-quarantine。
func (m *Manager) payloadRootFor(path string) string {
	if dev, err := deviceOf(path); err == nil && dev == m.dataDev {
		return m.Payload
	}
	mount := mountPointOf(path)
	if mount == "" {
		return m.Payload
	}
	return filepath.Join(mount, payloadDirName)
}

// pruneEmptyPayload 清理还原后留下的空批次目录。
func (m *Manager) pruneEmptyPayload(batch *Batch) {
	dirs := make(map[string]struct{})
	for _, e := range batch.Entries {
		dirs[filepath.Dir(e.StoredPath)] = struct{}{}
	}
	for dir := range dirs {
		_ = os.Remove(dir) // 仅在为空时成功
	}
}

func summarize(batch *Batch) BatchStatus {
	moved, failed := 0, 0
	for _, e := range batch.Entries {
		switch e.Status {
		case EntryMoved:
			moved++
		case EntryFailed:
			failed++
		}
	}
	switch {
	case moved == 0:
		return BatchFailed
	case failed > 0:
		return BatchPartial
	default:
		return BatchActive
	}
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
