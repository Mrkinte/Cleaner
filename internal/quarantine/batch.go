// Package quarantine 实现可撤销的删除：目标被原子重命名进隔离区而非直接删除，
// 保留元数据以便还原，超过保留期后由过期任务释放。
//
// 隔离负载按设备就近放置：数据目录与目标同设备时使用 DataDir/payload，
// 否则使用 <挂载点>/.cleaner-quarantine。批次元数据统一存放在 DataDir/batches。
package quarantine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// EntryStatus 是单个条目的处置状态。
type EntryStatus string

const (
	// EntryPending 已计划，尚未执行移动。
	EntryPending EntryStatus = "pending"
	// EntryMoved 已移入隔离区，可还原。
	EntryMoved EntryStatus = "moved"
	// EntryRestored 已还原回原始位置。
	EntryRestored EntryStatus = "restored"
	// EntryPurged 已被彻底释放。
	EntryPurged EntryStatus = "purged"
	// EntryFailed 执行失败。
	EntryFailed EntryStatus = "failed"
)

// BatchStatus 是一次清理批次的状态。
type BatchStatus string

const (
	BatchActive   BatchStatus = "active"
	BatchPartial  BatchStatus = "partial"
	BatchRestored BatchStatus = "restored"
	BatchPurged   BatchStatus = "purged"
	BatchFailed   BatchStatus = "failed"
)

// Entry 是一个被隔离的目录。
type Entry struct {
	ID           string      `json:"id"`
	AppName      string      `json:"appName"`
	Category     string      `json:"category"`
	Volume       string      `json:"volume"`
	OriginalPath string      `json:"originalPath"`
	StoredPath   string      `json:"storedPath"`
	SizeBytes    int64       `json:"sizeBytes"`
	Status       EntryStatus `json:"status"`
	Error        string      `json:"error,omitempty"`
	MovedAt      time.Time   `json:"movedAt,omitempty"`
}

// Batch 是一次清理操作，也是回滚的最小单位。
type Batch struct {
	ID        string      `json:"id"`
	Status    BatchStatus `json:"status"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
	ExpiresAt time.Time   `json:"expiresAt"`
	Entries   []Entry     `json:"entries"`
}

// MovableBytes 是当前仍占用隔离区的字节数（已还原/已释放的不计入）。
func (b *Batch) MovableBytes() int64 {
	var total int64
	for _, e := range b.Entries {
		if e.Status == EntryMoved {
			total += e.SizeBytes
		}
	}
	return total
}

// RestorableCount 是仍可还原的条目数。
func (b *Batch) RestorableCount() int {
	n := 0
	for _, e := range b.Entries {
		if e.Status == EntryMoved {
			n++
		}
	}
	return n
}

// Store 负责批次元数据的持久化，每次状态变更都落盘。
type Store struct {
	Dir string
}

// Save 原子写入批次文件。
func (s Store) Save(b *Batch) error {
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return err
	}
	b.UpdatedAt = time.Now()

	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	final := filepath.Join(s.Dir, b.ID+".json")
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}

// Load 读取一个批次。
func (s Store) Load(id string) (*Batch, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, id+".json"))
	if err != nil {
		return nil, err
	}
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		return nil, err
	}
	return &batch, nil
}

// Exists 判断批次记录是否已存在。
func (s Store) Exists(id string) bool {
	if s.Dir == "" || !validBatchID(id) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.Dir, id+".json"))
	return err == nil
}

// Delete 删除批次记录。
func (s Store) Delete(id string) error {
	if !validBatchID(id) {
		return errors.New("批次 ID 非法")
	}
	return os.Remove(filepath.Join(s.Dir, id+".json"))
}

func validBatchID(id string) bool {
	if id == "" || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// List 按创建时间倒序列出所有批次。
func (s Store) List() ([]*Batch, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var batches []*Batch
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		b, lerr := s.Load(e.Name()[:len(e.Name())-len(".json")])
		if lerr != nil {
			continue
		}
		batches = append(batches, b)
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].CreatedAt.After(batches[j].CreatedAt) })
	return batches, nil
}
