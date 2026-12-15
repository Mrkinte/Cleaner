package fnos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

// TrashBucket 是回收站的一个分区，对应"某用户在某共享目录下"的回收站。
// 实际路径：/volN/<uid>/.@#local/trash/<共享名>/
type TrashBucket struct {
	Volume string
	UserID string
	Share  string
	Path   string
}

// Trash 负责发现回收站并枚举其内容。
type Trash struct {
	Layout Layout
}

// Buckets 枚举所有回收站分区。
func (t Trash) Buckets() []TrashBucket {
	var buckets []TrashBucket
	for _, vol := range t.Layout.Volumes {
		entries, err := os.ReadDir(vol)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			// 用户目录以 uid 命名
			if _, err := strconv.Atoi(e.Name()); err != nil {
				continue
			}
			base := filepath.Join(vol, e.Name(), TrashRel)
			shares, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, s := range shares {
				if !s.IsDir() {
					continue
				}
				buckets = append(buckets, TrashBucket{
					Volume: filepath.Base(vol),
					UserID: e.Name(),
					Share:  s.Name(),
					Path:   filepath.Join(base, s.Name()),
				})
			}
		}
	}
	return buckets
}

// PurgeResult 是一次回收站清理的统计。
type PurgeResult struct {
	Removed      int      `json:"removed"`
	Bytes        int64    `json:"bytes"`
	Buckets      int      `json:"buckets"`
	Failed       int      `json:"failed"`
	DryRun       bool     `json:"dryRun"`
	RetentionDay int      `json:"retentionDays"`
	FailedPaths  []string `json:"failedPaths,omitempty"`
}

// PurgeOlderThan 删除修改时间早于 threshold 的条目。
// dryRun 为 true 时只统计不删除。阈值必须为正数，拒绝无条件清空。
func (t Trash) PurgeOlderThan(ctx context.Context, retentionDays int, dryRun bool, now time.Time) (PurgeResult, error) {
	if retentionDays <= 0 {
		return PurgeResult{}, fmt.Errorf("保留天数必须大于 0，拒绝无条件清空回收站")
	}
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)
	result := PurgeResult{DryRun: dryRun, RetentionDay: retentionDays}

	for _, bucket := range t.Buckets() {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		result.Buckets++
		for _, entry := range t.Entries(bucket, true) {
			if entry.ModTime.After(cutoff) {
				continue
			}
			result.Removed++
			result.Bytes += entry.SizeBytes
			if dryRun {
				continue
			}
			if err := os.RemoveAll(entry.Path); err != nil {
				result.Removed--
				result.Bytes -= entry.SizeBytes
				result.Failed++
				result.FailedPaths = append(result.FailedPaths, entry.Path)
			}
		}
	}
	return result, nil
}

// PurgePaths 删除指定的回收站条目。
// 路径必须与某个分区的直接子项完全一致，不在回收站内的路径一律记为失败。
func (t Trash) PurgePaths(ctx context.Context, paths []string, dryRun bool) (PurgeResult, error) {
	if len(paths) == 0 {
		return PurgeResult{}, fmt.Errorf("未指定要删除的条目")
	}

	pending := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		pending[filepath.Clean(p)] = struct{}{}
	}

	result := PurgeResult{DryRun: dryRun}
	for _, bucket := range t.Buckets() {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		for _, entry := range t.Entries(bucket, true) {
			if _, ok := pending[entry.Path]; !ok {
				continue
			}
			delete(pending, entry.Path)
			result.Removed++
			result.Bytes += entry.SizeBytes
			if dryRun {
				continue
			}
			if err := os.RemoveAll(entry.Path); err != nil {
				result.Removed--
				result.Bytes -= entry.SizeBytes
				result.Failed++
				result.FailedPaths = append(result.FailedPaths, entry.Path)
			}
		}
	}

	for p := range pending {
		result.Failed++
		result.FailedPaths = append(result.FailedPaths, p)
	}
	return result, nil
}

// Entries 枚举某个回收站分区内的条目。computeSize 控制是否递归统计目录大小。
func (t Trash) Entries(b TrashBucket, computeSize bool) []model.TrashEntry {
	entries, err := os.ReadDir(b.Path)
	if err != nil {
		return nil
	}
	out := make([]model.TrashEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(b.Path, e.Name())
		var size int64
		if e.IsDir() {
			if computeSize {
				size = platform.DirSize(full)
			}
		} else {
			size = info.Size()
		}
		out = append(out, model.TrashEntry{
			Path:      full,
			Volume:    b.Volume,
			UserID:    b.UserID,
			Share:     b.Share,
			Name:      e.Name(),
			SizeBytes: size,
			ModTime:   info.ModTime(),
		})
	}
	return out
}
