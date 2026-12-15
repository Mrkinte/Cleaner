package quarantine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// defaultRetention 在配置缺失或非法时使用。
const defaultRetention = 7 * 24 * time.Hour

// Target 是一个待隔离的目标。
type Target struct {
	Path      string `json:"path"`
	AppName   string `json:"appName"`
	Category  string `json:"category"`
	Volume    string `json:"volume"`
	SizeBytes int64  `json:"sizeBytes"`
}

// Problem 描述某个目标被拒绝进入隔离流程的原因。
type Problem struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Manager 编排隔离、还原与释放，并通过 Mover 执行文件系统操作。
// 批次索引由本进程写入，Mover 只负责文件移动。
type Manager struct {
	Store     Store
	Mover     Mover
	Retention func() time.Duration

	mu sync.Mutex

	idMu   sync.Mutex
	lastID string
	idSeq  int
}

// New 构造使用本地执行器的管理器。
func New(dataDir string, roots []string, retention func() time.Duration) (*Manager, error) {
	mover, err := NewLocalMover(dataDir, roots)
	if err != nil {
		return nil, err
	}
	return NewWithMover(filepath.Join(dataDir, "batches"), mover, retention), nil
}

// NewWithMover 用给定的执行器构造管理器，执行器可以指向特权进程。
func NewWithMover(batchesDir string, mover Mover, retention func() time.Duration) *Manager {
	return &Manager{
		Store:     Store{Dir: batchesDir},
		Mover:     mover,
		Retention: retention,
	}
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

// nextBatchID 以创建时间生成批次 ID，同秒重复时追加序号。
func (m *Manager) nextBatchID(now time.Time) string {
	m.idMu.Lock()
	defer m.idMu.Unlock()

	base := now.Format("2006-01-02-150405")
	if base != m.lastID {
		m.lastID = base
		m.idSeq = 1
	}
	for {
		id := base
		if m.idSeq > 1 {
			id = fmt.Sprintf("%s-%d", base, m.idSeq)
		}
		m.idSeq++
		if !m.Store.Exists(id) {
			return id
		}
	}
}

// Plan 校验目标并生成待执行的批次。此阶段不触碰任何文件。
func (m *Manager) Plan(ctx context.Context, targets []Target) (*Batch, []Problem, error) {
	now := time.Now()
	batch := &Batch{
		ID:        m.nextBatchID(now),
		Status:    BatchActive,
		CreatedAt: now,
		UpdatedAt: now,
		ExpiresAt: now.Add(m.retention()),
		Entries:   []Entry{},
	}

	if len(targets) == 0 {
		batch.Status = BatchFailed
		return batch, nil, nil
	}

	entries, problems, err := m.Mover.Plan(ctx, batch.ID, targets)
	if err != nil {
		return nil, nil, err
	}
	batch.Entries = entries
	if len(entries) == 0 {
		batch.Status = BatchFailed
	}
	return batch, problems, nil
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

	indices, pending := selectEntries(batch.Entries, func(e Entry) bool {
		return e.Status == EntryPending
	})
	if err := m.Mover.Move(ctx, pending, func(i int, entry Entry) error {
		batch.Entries[indices[i]] = entry
		return m.Store.Save(batch)
	}); err != nil {
		return err
	}

	batch.Status = summarize(batch)
	return m.Store.Save(batch)
}

// Restore 把批次里所有仍处于隔离状态的条目还原回原始位置。
func (m *Manager) Restore(ctx context.Context, id string) (*Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, err := m.Store.Load(id)
	if err != nil {
		return nil, err
	}

	indices, moved := selectEntries(batch.Entries, func(e Entry) bool {
		return e.Status == EntryMoved
	})
	if err := m.Mover.Restore(ctx, moved, func(i int, entry Entry) error {
		batch.Entries[indices[i]] = entry
		return nil
	}); err != nil {
		return batch, err
	}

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

	indices, moved := selectEntries(batch.Entries, func(e Entry) bool {
		return e.Status == EntryMoved
	})
	if err := m.Mover.Purge(ctx, moved, func(i int, entry Entry) error {
		batch.Entries[indices[i]] = entry
		return nil
	}); err != nil {
		return batch, err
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

// selectEntries 按条件筛出条目，同时返回其原始下标。
func selectEntries(entries []Entry, keep func(Entry) bool) ([]int, []Entry) {
	indices := make([]int, 0, len(entries))
	subset := make([]Entry, 0, len(entries))
	for i, entry := range entries {
		if !keep(entry) {
			continue
		}
		indices = append(indices, i)
		subset = append(subset, entry)
	}
	return indices, subset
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
