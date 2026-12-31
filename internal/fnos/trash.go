package fnos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

const trashRecordAttr = "user.trim-trashbin-record"

// TrashBucket 是用户的回收站根目录。
// 路径：/volN/<uid>/.@#local/trash/
type TrashBucket struct {
	Volume string
	UserID string
	Path   string
	Root   string
}

// Trash 负责发现回收站并枚举其内容。
type Trash struct {
	Layout Layout
}

// Buckets 枚举所有用户的回收站根目录。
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
			info, err := os.Stat(base)
			if err != nil || !info.IsDir() {
				continue
			}
			buckets = append(buckets, TrashBucket{
				Volume: filepath.Base(vol),
				UserID: e.Name(),
				Path:   base,
				Root:   vol,
			})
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

// PurgeOlderThan 清理删除时间早于 threshold 的条目。
// dryRun 为 true 时仅统计；retentionDays 必须大于 0。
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
// 允许删除回收站根目录内的子路径；根目录本身及回收站之外的路径记为失败。
func (t Trash) PurgePaths(ctx context.Context, paths []string, dryRun bool) (PurgeResult, error) {
	if len(paths) == 0 {
		return PurgeResult{}, fmt.Errorf("未指定要删除的条目")
	}

	candidates := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "." {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		candidates = append(candidates, clean)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return len(candidates[i]) < len(candidates[j])
	})
	kept := candidates[:0]
	for _, p := range candidates {
		nested := false
		for _, parent := range kept {
			if strings.HasPrefix(p, parent+string(os.PathSeparator)) {
				nested = true
				break
			}
		}
		if !nested {
			kept = append(kept, p)
		}
	}

	pending := make(map[string]struct{}, len(kept))
	for _, p := range kept {
		pending[p] = struct{}{}
	}

	result := PurgeResult{DryRun: dryRun}
	for _, bucket := range t.Buckets() {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		for p := range pending {
			if !isWithinPath(bucket.Path, p) {
				continue
			}
			if err := checkTrashAncestors(bucket.Path, p, true); err != nil {
				continue
			}
			info, err := os.Lstat(p)
			if err != nil {
				continue
			}
			delete(pending, p)
			var size int64
			if info.IsDir() {
				size = platform.DirSize(p)
			} else {
				size = info.Size()
			}
			result.Removed++
			result.Bytes += size
			if dryRun {
				continue
			}
			if err := os.RemoveAll(p); err != nil {
				result.Removed--
				result.Bytes -= size
				result.Failed++
				result.FailedPaths = append(result.FailedPaths, p)
			}
		}
	}

	for p := range pending {
		result.Failed++
		result.FailedPaths = append(result.FailedPaths, p)
	}
	return result, nil
}

// Children 枚举回收站内指定目录的直接子项，路径必须位于回收站根目录内。
func (t Trash) Children(path string) ([]model.TrashEntry, error) {
	trimmed := strings.TrimSpace(path)
	if !filepath.IsAbs(trimmed) {
		return nil, invalidRecyclePath("回收站路径必须是绝对路径")
	}
	clean := filepath.Clean(trimmed)
	bucket, ok := t.bucketFor(clean)
	if !ok {
		return nil, invalidRecyclePath("路径不在回收站内")
	}
	if err := checkTrashAncestors(bucket.Path, clean, false); err != nil {
		return nil, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, invalidRecyclePath("路径不存在")
		}
		return nil, fmt.Errorf("读取路径失败: %w", err)
	}
	if !info.IsDir() {
		return nil, invalidRecyclePath("目标不是目录")
	}
	return readTrashEntries(bucket, clean, true), nil
}

// Entries 枚举用户回收站内的条目，computeSize 控制是否递归统计目录大小。
func (t Trash) Entries(b TrashBucket, computeSize bool) []model.TrashEntry {
	return readTrashEntries(b, b.Path, computeSize)
}

func readTrashEntries(b TrashBucket, dir string, computeSize bool) []model.TrashEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]model.TrashEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dir, e.Name())
		var size int64
		if e.IsDir() {
			if computeSize {
				size = platform.DirSize(full)
			}
		} else {
			size = info.Size()
		}
		modTime := info.ModTime()
		if deletedAt, ok := trashDeleteTime(full); ok {
			modTime = deletedAt
		}
		originalPath := full
		if rel, err := filepath.Rel(b.Path, full); err == nil {
			originalPath = filepath.Join(b.Root, b.UserID, rel)
		}
		out = append(out, model.TrashEntry{
			Path:         full,
			OriginalPath: originalPath,
			Volume:       b.Volume,
			UserID:       b.UserID,
			Name:         e.Name(),
			IsDir:        e.IsDir(),
			SizeBytes:    size,
			ModTime:      modTime,
		})
	}
	return out
}

func trashDeleteTime(path string) (time.Time, bool) {
	buf := make([]byte, 256)
	n, err := syscall.Getxattr(path, trashRecordAttr, buf)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	for _, part := range strings.Split(string(buf[:n]), ",") {
		if !strings.HasPrefix(part, "t:") {
			continue
		}
		sec, err := strconv.ParseInt(strings.TrimPrefix(part, "t:"), 10, 64)
		if err == nil && sec > 0 {
			return time.Unix(sec, 0), true
		}
	}
	return time.Time{}, false
}

func (t Trash) bucketFor(path string) (TrashBucket, bool) {
	for _, bucket := range t.Buckets() {
		if path == bucket.Path || isWithinPath(bucket.Path, path) {
			return bucket, true
		}
	}
	return TrashBucket{}, false
}

func isWithinPath(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// checkTrashAncestors 逐级校验路径，拒绝包含符号链接的路径。
func checkTrashAncestors(bucketPath, target string, allowMissing bool) error {
	rel, err := filepath.Rel(bucketPath, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return invalidRecyclePath("路径不在回收站内")
	}
	if rel == "." {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	cur := bucketPath
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if allowMissing && os.IsNotExist(err) {
				continue
			}
			if os.IsNotExist(err) {
				return invalidRecyclePath("路径不存在")
			}
			return fmt.Errorf("读取路径失败: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return invalidRecyclePath("路径包含符号链接，禁止操作")
		}
		if i < len(parts)-1 && !info.IsDir() {
			return invalidRecyclePath("路径中间项不是目录")
		}
	}
	return nil
}
