package fnos

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

// maxJunkWarnings 限制单次扫描保留的告警条数。
const maxJunkWarnings = 100

// maxJunkSkips 限制单次扫描保留的跳过明细条数。
const maxJunkSkips = 100

// Junk 扫描并清理各存储空间中的跨系统垃圾文件。
// 只处理 /volN 这类数据空间，不触碰系统目录。
type Junk struct {
	Layout Layout
}

// skipDirName 判断是否跳过系统或内部目录，不进入其子树。
func skipDirName(name string) bool {
	if strings.HasPrefix(name, "@") || strings.HasPrefix(name, ".@") {
		return true
	}
	switch strings.ToLower(name) {
	case ".@#local", ".cleaner-quarantine", ".trashes", ".documentrevisions-v100",
		"$recycle.bin", "system volume information", "#snapshot", "#recycle":
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), ".trash-")
}

// MatchJunk 按名称判断是否为受支持的垃圾文件或元数据目录。
// 只做精确名称与前缀匹配，避免误删应用数据。
func MatchJunk(name string, isDir bool) (model.JunkKind, bool) {
	lower := strings.ToLower(name)
	if isDir {
		switch lower {
		case ".spotlight-v100", ".fseventsd":
			return model.JunkMacIndex, true
		case ".temporaryitems":
			return model.JunkMacMeta, true
		}
		return "", false
	}

	switch lower {
	case "thumbs.db", "ehthumbs.db", "ehthumbs_vista.db":
		return model.JunkWindowsThumb, true
	case "desktop.ini":
		return model.JunkWindowsIni, true
	case ".ds_store":
		return model.JunkMacFinder, true
	case ".localized", ".apdisk":
		return model.JunkMacMeta, true
	case ".directory":
		return model.JunkLinuxMeta, true
	}
	if strings.HasPrefix(lower, "._") && len(lower) > 2 {
		return model.JunkMacAppleDouble, true
	}
	return "", false
}

// junkHeadSize 是内容校验读取的前缀长度。
const junkHeadSize = 4096

// 各类型垃圾文件的固定文件头。
var (
	ole2Header        = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	dsStoreHeader     = []byte{0x00, 0x00, 0x00, 0x01, 'B', 'u', 'd', '1'}
	appleDoubleHeader = []byte{0x00, 0x05, 0x16, 0x07}
)

// verifyJunk 按内容确认名称命中的条目属于该类垃圾。
// 内容为空或类型无固定特征时放行。
func verifyJunk(path string, kind model.JunkKind, isDir bool) bool {
	if isDir {
		return verifyJunkDir(path, kind)
	}

	head, err := readHead(path, junkHeadSize)
	if err != nil {
		return false
	}
	if len(head) == 0 {
		return true
	}

	switch kind {
	case model.JunkWindowsThumb:
		return bytes.HasPrefix(head, ole2Header)
	case model.JunkMacFinder:
		return bytes.HasPrefix(head, dsStoreHeader)
	case model.JunkMacAppleDouble:
		return bytes.HasPrefix(head, appleDoubleHeader)
	case model.JunkWindowsIni:
		return iniHasSection(head, ".shellclassinfo") ||
			iniHasSection(head, "localizedfilenames") ||
			iniHasSection(head, "extshellfolderviews")
	case model.JunkLinuxMeta:
		return iniHasSection(head, "desktop entry")
	default:
		return true
	}
}

// verifyJunkDir 校验目录类垃圾的特征文件。
func verifyJunkDir(path string, kind model.JunkKind) bool {
	if kind != model.JunkMacIndex {
		return true
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		switch name {
		case "store.db", ".store.db", "fseventsd-uuid":
			return true
		}
		if isHexName(name) {
			return true
		}
	}
	return false
}

// isHexName 识别 fseventsd 的十六进制事件文件名。
func isHexName(name string) bool {
	if len(name) < 8 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

func iniHasSection(head []byte, section string) bool {
	return strings.Contains(strings.ToLower(string(head)), "["+section+"]")
}

func readHead(path string, size int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	buf := make([]byte, size)
	n, err := io.ReadFull(file, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

// Scan 遍历所有存储空间，收集垃圾文件。
// 不跟随符号链接，不进入其他挂载点。
func (j Junk) Scan(ctx context.Context, report func(percent int, message string)) (*model.JunkReport, error) {
	if report == nil {
		report = func(int, string) {}
	}

	started := time.Now()
	rep := &model.JunkReport{
		ID:        started.Format("20060102-150405"),
		StartedAt: started,
		Volumes:   j.Layout.Volumes,
		Entries:   []model.JunkEntry{},
		Warnings:  []string{},
		Skipped:   []model.JunkSkip{},
	}
	report(5, "准备扫描存储空间")

	mounts := mountPointSet()
	for i, vol := range j.Layout.Volumes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		percent := 5
		if len(j.Layout.Volumes) > 0 {
			percent = 5 + 90*i/len(j.Layout.Volumes)
		}
		report(percent, fmt.Sprintf("扫描 %s", vol))

		if err := j.scanVolume(ctx, vol, mounts, rep); err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			rep.Warnings = appendJunkWarning(rep.Warnings, "扫描 "+vol+" 失败: "+err.Error())
		}
	}

	sort.SliceStable(rep.Entries, func(a, b int) bool {
		left, right := rep.Entries[a], rep.Entries[b]
		if left.Volume != right.Volume {
			return left.Volume < right.Volume
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		if left.SizeBytes != right.SizeBytes {
			return left.SizeBytes > right.SizeBytes
		}
		return left.Path < right.Path
	})
	for _, entry := range rep.Entries {
		rep.TotalCount++
		rep.TotalBytes += entry.SizeBytes
	}
	rep.FinishedAt = time.Now()
	report(100, fmt.Sprintf("扫描完成，共发现 %d 项", rep.TotalCount))
	return rep, nil
}

// scanVolume 遍历单个存储空间。
// 不进入其他挂载点：btrfs 子卷会有独立的 st_dev，不能按设备号判断，
// 否则会把 /vol1/1000 这类用户子卷整体跳过。
func (j Junk) scanVolume(ctx context.Context, vol string, mounts map[string]struct{}, rep *model.JunkReport) error {
	return filepath.WalkDir(vol, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == vol {
				return err
			}
			rep.Warnings = appendJunkWarning(rep.Warnings, "无法读取 "+path+": "+err.Error())
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if path == vol {
			return nil
		}

		name := entry.Name()
		if entry.IsDir() {
			if _, isMount := mounts[path]; isMount {
				return fs.SkipDir
			}
			if skipDirName(name) {
				return fs.SkipDir
			}
			kind, matched := MatchJunk(name, true)
			if !matched {
				return nil
			}
			if !verifyJunk(path, kind, true) {
				appendJunkSkip(rep, path, name, true)
				return nil
			}
			rep.Entries = append(rep.Entries, model.JunkEntry{
				Path:      path,
				Name:      name,
				Kind:      kind,
				Volume:    filepath.Base(vol),
				SizeBytes: platform.DirSize(path),
				IsDir:     true,
				ModTime:   modTimeOf(entry),
			})
			return fs.SkipDir
		}

		if !entry.Type().IsRegular() {
			return nil
		}
		kind, matched := MatchJunk(name, false)
		if !matched {
			return nil
		}
		if !verifyJunk(path, kind, false) {
			appendJunkSkip(rep, path, name, false)
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return nil
		}
		rep.Entries = append(rep.Entries, model.JunkEntry{
			Path:      path,
			Name:      name,
			Kind:      kind,
			Volume:    filepath.Base(vol),
			SizeBytes: info.Size(),
			ModTime:   info.ModTime(),
		})
		return nil
	})
}

// JunkDeleteResult 是一次垃圾文件删除的统计。
type JunkDeleteResult struct {
	Removed     int           `json:"removed"`
	Bytes       int64         `json:"bytes"`
	Failed      int           `json:"failed"`
	FailedPaths []string      `json:"failedPaths,omitempty"`
	FailedItems []JunkFailure `json:"failedItems,omitempty"`
	Executed    bool          `json:"executed"`
}

// JunkFailure 是一个删除失败的条目及原因。
type JunkFailure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Delete 删除给定的垃圾文件。dryRun 为 true 时只统计不删除。
// 每个路径都会重新校验：必须位于已挂载存储空间内、名称命中规则、不是符号链接。
func (j Junk) Delete(paths []string, dryRun bool) JunkDeleteResult {
	result := JunkDeleteResult{Executed: !dryRun}
	for _, raw := range paths {
		clean := filepath.Clean(raw)
		if !j.insideVolume(clean) {
			result.fail(clean, "不在存储空间内")
			continue
		}

		info, err := os.Lstat(clean)
		if err != nil {
			result.fail(clean, "无法访问: "+err.Error())
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			result.fail(clean, "符号链接")
			continue
		}
		kind, matched := MatchJunk(filepath.Base(clean), info.IsDir())
		if !matched || !verifyJunk(clean, kind, info.IsDir()) {
			result.fail(clean, "名称或内容与跨系统遗留规则不符")
			continue
		}

		var size int64
		if info.IsDir() {
			size = platform.DirSize(clean)
		} else {
			size = info.Size()
		}

		if !dryRun {
			if info.IsDir() {
				err = os.RemoveAll(clean)
			} else {
				err = os.Remove(clean)
			}
			if err != nil {
				result.fail(clean, err.Error())
				continue
			}
		}

		result.Removed++
		result.Bytes += size
	}
	return result
}

func (r *JunkDeleteResult) fail(path, reason string) {
	r.Failed++
	if len(r.FailedPaths) >= maxJunkWarnings {
		return
	}
	r.FailedPaths = append(r.FailedPaths, path)
	r.FailedItems = append(r.FailedItems, JunkFailure{Path: path, Reason: reason})
}

// insideVolume 判断路径是否位于某个存储空间内部，且不是空间根本身。
func (j Junk) insideVolume(path string) bool {
	if path == "" || !filepath.IsAbs(path) || path == "/" {
		return false
	}
	for _, segment := range strings.Split(path, string(os.PathSeparator)) {
		if segment == ".." {
			return false
		}
	}
	for _, vol := range j.Layout.Volumes {
		root := filepath.Clean(vol)
		if path == root {
			return false
		}
		if strings.HasPrefix(path, root+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func appendJunkSkip(rep *model.JunkReport, path, name string, isDir bool) {
	rep.SkippedCount++
	if len(rep.Skipped) >= maxJunkSkips {
		return
	}
	rep.Skipped = append(rep.Skipped, model.JunkSkip{Path: path, Name: name, IsDir: isDir})
}

func appendJunkWarning(list []string, message string) []string {
	if len(list) >= maxJunkWarnings {
		return list
	}
	return append(list, message)
}

func modTimeOf(entry fs.DirEntry) time.Time {
	info, err := entry.Info()
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// mountPointSet 返回当前所有挂载点，用于避免递归进入其他文件系统。
func mountPointSet() map[string]struct{} {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil
	}
	defer f.Close()

	set := make(map[string]struct{})
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		set[unescapeMountPath(fields[1])] = struct{}{}
	}
	return set
}

// unescapeMountPath 还原 /proc/mounts 中的八进制转义（如空格 \040）。
func unescapeMountPath(path string) string {
	return mountEscape.ReplaceAllStringFunc(path, func(token string) string {
		value, err := strconv.ParseUint(token[1:], 8, 8)
		if err != nil {
			return token
		}
		return string(rune(value))
	})
}

var mountEscape = regexp.MustCompile(`\\[0-7]{3}`)
