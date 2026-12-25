package fnos

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// DiskWindowDepth 是下钻窗口的层数。
	DiskWindowDepth = 5
	// DiskMinSectorAngle 是图表扇区最小可见角度（弧度），小于该角度的节点不进入窗口。
	DiskMinSectorAngle = 0.03
	// maxDiskWarnings 是告警条数上限。
	maxDiskWarnings = 100
)

// 存储空间根下的快照目录，内容与线上数据共享 extent，不参与体积统计。
var snapshotDirNames = map[string]struct{}{
	"@snapshot": {},
	"#snapshot": {},
}

// Disk 聚合存储空间的目录体积。
type Disk struct {
	Layout Layout
}

// DiskEntry 是遍历得到的一个文件或目录节点。
// 目录的 SizeBytes 与 ItemCount 为子树聚合值，ItemCount 不包含目录自身。
type DiskEntry struct {
	Name       string
	Path       string
	ParentPath string
	IsDir      bool
	SizeBytes  int64
	ItemCount  int
	ModTime    time.Time
	CTime      time.Time
}

// DiskSink 接收遍历过程回调，顺序为目录进入、子文件访问、目录结束。
// 目录结束时其子节点均已回调完成。
type DiskSink interface {
	BeginDir(dir DiskEntry) error
	VisitFile(file DiskEntry) error
	EndDir(dir DiskEntry) error
}

// WalkResult 是一次遍历的汇总。
type WalkResult struct {
	Roots    []DiskEntry
	Warnings []string
}

// ResolveRoots 解析扫描根路径。root 为空时返回全部存储空间。
func (d Disk) ResolveRoots(root string) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		if len(d.Layout.Volumes) == 0 {
			return nil, errors.New("未发现存储空间")
		}
		return d.Layout.Volumes, nil
	}

	clean := filepath.Clean(root)
	if !filepath.IsAbs(clean) {
		return nil, errors.New("路径必须是绝对路径")
	}
	if !d.insideVolume(clean) {
		return nil, errors.New("路径不在存储空间内")
	}

	info, err := os.Lstat(clean)
	if err != nil {
		return nil, fmt.Errorf("无法访问 %s: %w", clean, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("路径不能是符号链接")
	}
	if !info.IsDir() {
		return nil, errors.New("路径不是目录")
	}
	return []string{clean}, nil
}

func (d Disk) insideVolume(path string) bool {
	for _, vol := range d.Layout.Volumes {
		root := filepath.Clean(vol)
		if path == root || strings.HasPrefix(path, root+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// Walk 遍历目录树，每个文件与目录按后序回调给 sink，不在内存保留整棵树。
func (d Disk) Walk(ctx context.Context, root string, progress func(percent int, message string), sink DiskSink) (WalkResult, error) {
	if progress == nil {
		progress = func(int, string) {}
	}
	if sink == nil {
		return WalkResult{}, errors.New("缺少遍历回调")
	}
	if err := ctx.Err(); err != nil {
		return WalkResult{}, err
	}

	roots, err := d.ResolveRoots(root)
	if err != nil {
		return WalkResult{}, err
	}

	walker := &diskWalker{ctx: ctx, mounts: mountPointSet(), volumes: volumeSet(d.Layout.Volumes), warnings: []string{}}
	result := WalkResult{Roots: make([]DiskEntry, 0, len(roots)), Warnings: []string{}}

	progress(3, "准备扫描存储空间")
	for i, target := range roots {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		base := 3 + 95*i/len(roots)
		span := 95 / len(roots)
		onChild := func(done, total int) {
			percent := base
			if total > 0 {
				percent = base + span*done/total
			}
			progress(percent, fmt.Sprintf("扫描 %s（%d/%d）", target, done, total))
		}

		entry := DiskEntry{Name: filepath.Base(target), Path: target, IsDir: true}
		if info, lerr := os.Lstat(target); lerr == nil {
			entry.ModTime = info.ModTime()
			entry.CTime = ctimeOf(info)
		}
		entry, err = walker.walkDir(entry, onChild, sink)
		if err != nil {
			return result, err
		}
		result.Roots = append(result.Roots, entry)
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Warnings = walker.warnings
	total := 0
	for _, r := range result.Roots {
		total += r.ItemCount
	}
	progress(100, fmt.Sprintf("扫描完成，共 %d 项", total))
	return result, nil
}

type diskWalker struct {
	ctx     context.Context
	mounts  map[string]struct{}
	volumes map[string]struct{}

	warnMu   sync.Mutex
	warnings []string
}

func volumeSet(volumes []string) map[string]struct{} {
	set := make(map[string]struct{}, len(volumes))
	for _, vol := range volumes {
		set[filepath.Clean(vol)] = struct{}{}
	}
	return set
}

func (w *diskWalker) walkDir(entry DiskEntry, onChild func(done, total int), sink DiskSink) (DiskEntry, error) {
	if err := w.ctx.Err(); err != nil {
		return entry, err
	}
	if err := sink.BeginDir(entry); err != nil {
		return entry, err
	}

	entries, err := os.ReadDir(entry.Path)
	if err != nil {
		w.warn("无法读取 " + entry.Path + ": " + err.Error())
		if err := sink.EndDir(entry); err != nil {
			return entry, err
		}
		return entry, nil
	}

	total := len(entries)
	done := 0
	for _, de := range entries {
		if err := w.ctx.Err(); err != nil {
			return entry, err
		}
		child, ok := w.childEntry(entry.Path, de)
		if !ok {
			done++
			if onChild != nil {
				onChild(done, total)
			}
			continue
		}
		if child.IsDir {
			if w.isMount(child.Path) || w.isSnapshotDir(entry.Path, child.Name) {
				done++
				if onChild != nil {
					onChild(done, total)
				}
				continue
			}
			child, err = w.walkDir(child, nil, sink)
			if err != nil {
				return entry, err
			}
		} else if err := sink.VisitFile(child); err != nil {
			return entry, err
		}
		entry.SizeBytes += child.SizeBytes
		entry.ItemCount += 1 + child.ItemCount
		done++
		if onChild != nil {
			onChild(done, total)
		}
	}

	if err := sink.EndDir(entry); err != nil {
		return entry, err
	}
	return entry, nil
}

// 符号链接不跟随，仅统计普通文件与目录。
func (w *diskWalker) childEntry(parent string, de fs.DirEntry) (DiskEntry, bool) {
	info, err := de.Info()
	if err != nil {
		w.warn("无法读取 " + filepath.Join(parent, de.Name()) + ": " + err.Error())
		return DiskEntry{}, false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return DiskEntry{}, false
	}
	path := filepath.Join(parent, de.Name())
	if info.IsDir() {
		return DiskEntry{
			Name:       de.Name(),
			Path:       path,
			ParentPath: parent,
			IsDir:      true,
			ModTime:    info.ModTime(),
			CTime:      ctimeOf(info),
		}, true
	}
	if !info.Mode().IsRegular() {
		return DiskEntry{}, false
	}
	return DiskEntry{
		Name:       de.Name(),
		Path:       path,
		ParentPath: parent,
		SizeBytes:  info.Size(),
		ModTime:    info.ModTime(),
		CTime:      ctimeOf(info),
	}, true
}

func (w *diskWalker) isMount(path string) bool {
	if len(w.mounts) == 0 {
		return false
	}
	_, ok := w.mounts[path]
	return ok
}

func (w *diskWalker) isSnapshotDir(parent, name string) bool {
	if _, ok := w.volumes[parent]; !ok {
		return false
	}
	_, ok := snapshotDirNames[strings.ToLower(name)]
	return ok
}

func (w *diskWalker) warn(message string) {
	w.warnMu.Lock()
	defer w.warnMu.Unlock()
	if len(w.warnings) >= maxDiskWarnings {
		return
	}
	w.warnings = append(w.warnings, message)
}

func ctimeOf(info os.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	}
	return info.ModTime()
}
