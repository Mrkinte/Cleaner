// Package store 负责扫描结果的持久化，使用单个 JSON 文件。
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/marjin/cleaner/internal/model"
)

// Store 是扫描结果的持久化仓库。
type Store struct {
	Dir string
}

// New 创建仓库并确保目录存在。
func New(dir string) (Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Store{}, err
	}
	return Store{Dir: dir}, nil
}

// Save 写入一份报告。
func (s Store) Save(r *model.Report) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Dir, r.ID+".json"), b, 0o640)
}

// Load 按 ID 读取报告。
func (s Store) Load(id string) (*model.Report, error) {
	if strings.ContainsAny(id, `/\`) {
		return nil, os.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, id+".json"))
	if err != nil {
		return nil, err
	}
	var r model.Report
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Meta 是报告的摘要信息。
type Meta struct {
	ID      string    `json:"id"`
	ModTime time.Time `json:"modTime"`
	Size    int64     `json:"size"`
}

// List 按时间倒序列出所有报告。
func (s Store) List() ([]Meta, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	metas := make([]Meta, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		metas = append(metas, Meta{
			ID:      strings.TrimSuffix(e.Name(), ".json"),
			ModTime: info.ModTime(),
			Size:    info.Size(),
		})
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].ModTime.After(metas[j].ModTime) })
	return metas, nil
}
