package fnos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/mrkinte/cleaner/internal/model"
)

const (
	// MaxTargetedEntries 是单次扫描保留的条目上限。
	MaxTargetedEntries  = 5000
	maxTargetedWarnings = 100
)

// Targeted 按条件筛选指定目录下的文件与目录。
type Targeted struct {
	Layout Layout
}

type targetedMatches struct {
	entries []model.TargetedEntry
	count   int
	bytes   int64
}

func (m *targetedMatches) merge(other targetedMatches) {
	m.count += other.count
	m.bytes += other.bytes
	room := MaxTargetedEntries - len(m.entries)
	if room <= 0 || len(other.entries) == 0 {
		return
	}
	if len(other.entries) > room {
		other.entries = other.entries[:room]
	}
	m.entries = append(m.entries, other.entries...)
}

type walkOutcome struct {
	size    int64
	matches targetedMatches
}

type targetedPattern struct {
	value string
	glob  bool
}

type targetedWalker struct {
	ctx      context.Context
	query    model.TargetedQuery
	patterns []targetedPattern
	excludes []targetedPattern
	mounts   map[string]struct{}
	progress func(percent int, message string)

	percent  int
	visited  int
	warnings []string
}

// Scan 按条件扫描指定父目录。
func (t Targeted) Scan(ctx context.Context, query model.TargetedQuery, progress func(percent int, message string)) (*model.TargetedReport, error) {
	if progress == nil {
		progress = func(int, string) {}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	normalized, patterns, excludes, err := t.normalizeQuery(query)
	if err != nil {
		return nil, err
	}

	started := time.Now()
	progress(5, "准备扫描 "+normalized.Root)

	w := &targetedWalker{
		ctx:      ctx,
		query:    normalized,
		patterns: patterns,
		excludes: excludes,
		mounts:   mountPointSet(),
		progress: progress,
		percent:  5,
		warnings: []string{},
	}
	outcome, err := w.walkDir(normalized.Root, 0, true)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	entries := outcome.matches.entries
	if entries == nil {
		entries = []model.TargetedEntry{}
	}
	report := &model.TargetedReport{
		ID:         started.Format("20060102-150405"),
		StartedAt:  started,
		FinishedAt: time.Now(),
		Query:      normalized,
		Entries:    entries,
		TotalCount: outcome.matches.count,
		TotalBytes: outcome.matches.bytes,
		Truncated:  outcome.matches.count > MaxTargetedEntries,
		Warnings:   w.warnings,
	}
	progress(100, fmt.Sprintf("扫描完成，共匹配 %d 项", report.TotalCount))
	return report, nil
}

func (t Targeted) normalizeQuery(query model.TargetedQuery) (model.TargetedQuery, []targetedPattern, []targetedPattern, error) {
	root := strings.TrimSpace(query.Root)
	if root == "" {
		return query, nil, nil, invalidTargeted("请选择要清理的父目录")
	}
	clean := filepath.Clean(root)
	if !filepath.IsAbs(clean) {
		return query, nil, nil, invalidTargeted("父目录必须是绝对路径")
	}
	disk := Disk{Layout: t.Layout}
	if !disk.insideVolume(clean) {
		return query, nil, nil, invalidTargeted("父目录必须位于存储空间内")
	}
	base := filepath.Base(clean)
	if strings.HasPrefix(base, ".") || strings.HasPrefix(base, "@") || strings.Contains(clean, string(os.PathSeparator)+TrashRel) {
		return query, nil, nil, invalidTargeted("该目录不支持定向清理")
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return query, nil, nil, invalidTargeted("无法访问父目录: " + err.Error())
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return query, nil, nil, invalidTargeted("父目录不能是符号链接")
	}
	if !info.IsDir() {
		return query, nil, nil, invalidTargeted("父目录必须是一个目录")
	}

	query.Root = clean
	switch query.Target {
	case "", model.TargetedTargetFile:
		query.Target = model.TargetedTargetFile
	case model.TargetedTargetDir, model.TargetedTargetBoth:
	default:
		return query, nil, nil, invalidTargeted("匹配对象类型不正确")
	}
	if query.MinSize < 0 || query.MaxSize < 0 {
		return query, nil, nil, invalidTargeted("大小范围不能为负数")
	}
	if query.MaxSize > 0 && query.MinSize > query.MaxSize {
		return query, nil, nil, invalidTargeted("最小大小不能大于最大大小")
	}
	if query.CreatedFrom < 0 || query.CreatedTo < 0 || query.ModifiedFrom < 0 || query.ModifiedTo < 0 {
		return query, nil, nil, invalidTargeted("日期范围不正确")
	}
	if query.CreatedFrom > 0 && query.CreatedTo > 0 && query.CreatedFrom > query.CreatedTo {
		return query, nil, nil, invalidTargeted("创建日期起始时间不能晚于结束时间")
	}
	if query.ModifiedFrom > 0 && query.ModifiedTo > 0 && query.ModifiedFrom > query.ModifiedTo {
		return query, nil, nil, invalidTargeted("修改日期起始时间不能晚于结束时间")
	}
	if query.MaxDepth < 0 {
		return query, nil, nil, invalidTargeted("最大扫描深度不能为负数")
	}

	patterns, err := compilePatterns(query.Patterns)
	if err != nil {
		return query, nil, nil, err
	}
	excludes, err := compilePatterns(query.Excludes)
	if err != nil {
		return query, nil, nil, err
	}
	query.Patterns = patternValues(patterns)
	query.Excludes = patternValues(excludes)
	return query, patterns, excludes, nil
}

func invalidTargeted(message string) error {
	return &model.InvalidError{Message: message}
}

func patternValues(patterns []targetedPattern) []string {
	values := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		values = append(values, pattern.value)
	}
	return values
}

// 含通配符的模式按 glob 匹配，其余按子串包含匹配。
func compilePatterns(raw []string) ([]targetedPattern, error) {
	patterns := make([]targetedPattern, 0, len(raw))
	for _, item := range raw {
		value := strings.ToLower(strings.TrimSpace(item))
		if value == "" {
			continue
		}
		glob := strings.ContainsAny(value, "*?[")
		if glob {
			if _, err := filepath.Match(value, "sample"); err != nil {
				return nil, invalidTargeted("通配符格式不正确: " + item)
			}
		}
		patterns = append(patterns, targetedPattern{value: value, glob: glob})
	}
	return patterns, nil
}

func matchPattern(name string, pattern targetedPattern) bool {
	lower := strings.ToLower(name)
	if pattern.glob {
		ok, err := filepath.Match(pattern.value, lower)
		return err == nil && ok
	}
	return strings.Contains(lower, pattern.value)
}

func matchAnyPattern(name string, patterns []targetedPattern) bool {
	for _, pattern := range patterns {
		if matchPattern(name, pattern) {
			return true
		}
	}
	return false
}

func matchTargetedName(name string, patterns []targetedPattern) bool {
	return len(patterns) == 0 || matchAnyPattern(name, patterns)
}

// collect 为 false 时仅统计子树大小。
func (w *targetedWalker) walkDir(dir string, depth int, collect bool) (walkOutcome, error) {
	var outcome walkOutcome
	if err := w.ctx.Err(); err != nil {
		return outcome, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		w.warn("无法读取 " + dir + ": " + err.Error())
		return outcome, nil
	}

	for _, entry := range entries {
		if err := w.ctx.Err(); err != nil {
			return outcome, err
		}
		w.tick()

		name := entry.Name()
		info, err := entry.Info()
		if err != nil {
			w.warn("无法读取 " + filepath.Join(dir, name) + ": " + err.Error())
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}

		path := filepath.Join(dir, name)
		childDepth := depth + 1

		if info.IsDir() {
			if w.skipDir(path, name) {
				continue
			}
			boundary := w.query.MaxDepth > 0 && childDepth >= w.query.MaxDepth
			if collect && boundary && !w.allowDirs() {
				continue
			}
			child, err := w.walkDir(path, childDepth, collect && !boundary)
			if err != nil {
				return outcome, err
			}
			outcome.size += child.size
			if !collect || !w.allowDirs() || !matchTargetedName(name, w.patterns) {
				outcome.matches.merge(child.matches)
				continue
			}
			if !w.matchDir(path, name, info, child.size) {
				outcome.matches.merge(child.matches)
				continue
			}
			entryItem := model.TargetedEntry{
				Path:       path,
				Name:       name,
				IsDir:      true,
				SizeBytes:  child.size,
				CreatedAt:  birthTimeOf(path, info),
				ModifiedAt: info.ModTime(),
			}
			outcome.matches.merge(targetedMatches{
				entries: []model.TargetedEntry{entryItem},
				count:   1,
				bytes:   child.size,
			})
			continue
		}

		if !info.Mode().IsRegular() {
			continue
		}
		size := info.Size()
		outcome.size += size
		if !collect {
			continue
		}
		if w.query.SkipHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if matchAnyPattern(name, w.excludes) {
			continue
		}
		if !w.allowFiles() || !matchTargetedName(name, w.patterns) {
			continue
		}
		if !withinSize(size, w.query) {
			continue
		}
		created := birthTimeOf(path, info)
		modified := info.ModTime()
		if !withinDateRange(created, w.query.CreatedFrom, w.query.CreatedTo) ||
			!withinDateRange(modified, w.query.ModifiedFrom, w.query.ModifiedTo) {
			continue
		}
		outcome.matches.count++
		outcome.matches.bytes += size
		if len(outcome.matches.entries) < MaxTargetedEntries {
			outcome.matches.entries = append(outcome.matches.entries, model.TargetedEntry{
				Path:       path,
				Name:       name,
				SizeBytes:  size,
				CreatedAt:  created,
				ModifiedAt: modified,
			})
		}
	}
	return outcome, nil
}

func (w *targetedWalker) skipDir(path, name string) bool {
	if _, isMount := w.mounts[path]; isMount {
		return true
	}
	if skipDirName(name) {
		return true
	}
	if w.query.SkipHidden && strings.HasPrefix(name, ".") {
		return true
	}
	return matchAnyPattern(name, w.excludes)
}

func (w *targetedWalker) allowFiles() bool {
	return w.query.Target == model.TargetedTargetFile || w.query.Target == model.TargetedTargetBoth
}

func (w *targetedWalker) allowDirs() bool {
	return w.query.Target == model.TargetedTargetDir || w.query.Target == model.TargetedTargetBoth
}

func (w *targetedWalker) matchDir(path, name string, info os.FileInfo, size int64) bool {
	if !withinSize(size, w.query) {
		return false
	}
	created := birthTimeOf(path, info)
	modified := info.ModTime()
	return withinDateRange(created, w.query.CreatedFrom, w.query.CreatedTo) &&
		withinDateRange(modified, w.query.ModifiedFrom, w.query.ModifiedTo)
}

func (w *targetedWalker) tick() {
	w.visited++
	if w.visited%200 != 0 || w.percent >= 95 {
		return
	}
	w.percent++
	w.progress(w.percent, fmt.Sprintf("扫描中，已访问 %d 项", w.visited))
}

func (w *targetedWalker) warn(message string) {
	if len(w.warnings) >= maxTargetedWarnings {
		return
	}
	w.warnings = append(w.warnings, message)
}

func withinSize(size int64, query model.TargetedQuery) bool {
	if size < query.MinSize {
		return false
	}
	return query.MaxSize <= 0 || size <= query.MaxSize
}

func withinDateRange(value time.Time, fromMS, toMS int64) bool {
	if fromMS > 0 && value.Before(time.UnixMilli(fromMS)) {
		return false
	}
	if toMS > 0 && value.After(time.UnixMilli(toMS)) {
		return false
	}
	return true
}

func birthTimeOf(path string, info os.FileInfo) time.Time {
	var stat unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &stat); err == nil &&
		stat.Mask&unix.STATX_BTIME != 0 && (stat.Btime.Sec != 0 || stat.Btime.Nsec != 0) {
		return time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec))
	}
	return ctimeOf(info)
}
