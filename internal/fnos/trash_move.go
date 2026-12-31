package fnos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
)

// MoveToTrashResult 描述一次移至回收站的结果。
type MoveToTrashResult struct {
	Path      string `json:"path"`
	TrashPath string `json:"trashPath"`
}

// TrashMoveFailure 是移至回收站失败的条目。
type TrashMoveFailure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// TrashMoveResult 是批量移至回收站的结果。
type TrashMoveResult struct {
	Moved  []string           `json:"moved"`
	Failed []TrashMoveFailure `json:"failed"`
}

// MoveToTrashMany 逐个移至回收站，单项失败不影响其余条目。
func (t Trash) MoveToTrashMany(ctx context.Context, paths []string) TrashMoveResult {
	result := TrashMoveResult{Moved: []string{}, Failed: []TrashMoveFailure{}}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			result.Failed = append(result.Failed, TrashMoveFailure{Path: path, Reason: err.Error()})
			continue
		}
		if _, err := t.MoveToTrash(ctx, path); err != nil {
			result.Failed = append(result.Failed, TrashMoveFailure{Path: path, Reason: err.Error()})
			continue
		}
		result.Moved = append(result.Moved, path)
	}
	return result
}

type movePlan struct {
	source   string
	userRoot string
	dest     string
	isDir    bool
}

// MoveToTrash 将指定目录或文件移动到当前用户的回收站，保留其在用户目录下的相对路径。
// 仅允许 /volN/<uid>/<目录> 及其子项，拒绝卷根、用户根、应用目录及符号链接路径。
func (t Trash) MoveToTrash(ctx context.Context, path string) (MoveToTrashResult, error) {
	if err := ctx.Err(); err != nil {
		return MoveToTrashResult{}, err
	}
	plan, err := t.planMove(path)
	if err != nil {
		return MoveToTrashResult{}, err
	}
	if err := ensureTrashDir(filepath.Dir(plan.dest), plan.userRoot); err != nil {
		return MoveToTrashResult{}, err
	}
	dest := uniqueTrashDest(plan.dest, plan.isDir)
	if err := os.Rename(plan.source, dest); err != nil {
		return MoveToTrashResult{}, fmt.Errorf("移至回收站失败: %w", err)
	}
	uid := 0
	if info, err := os.Stat(plan.userRoot); err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			uid = int(st.Uid)
		}
	}
	_ = syscall.Setxattr(dest, trashRecordAttr, []byte(fmt.Sprintf("u:%d,t:%d", uid, time.Now().Unix())), 0)
	return MoveToTrashResult{Path: plan.source, TrashPath: dest}, nil
}

func (t Trash) planMove(path string) (movePlan, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return movePlan{}, invalidRecyclePath("未指定要移至回收站的路径")
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		return movePlan{}, invalidRecyclePath("路径必须是绝对路径")
	}

	volume, rel, ok := t.volumeRelative(clean)
	if !ok {
		return movePlan{}, invalidRecyclePath("仅支持将存储空间内的目录或文件移至回收站")
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 {
		return movePlan{}, invalidRecyclePath("该位置不建议删除，如确需删除，请前往文件管理器中操作")
	}
	if !allDigits(parts[0]) {
		return movePlan{}, invalidRecyclePath("该位置不建议删除，如确需删除，请前往文件管理器中操作")
	}
	if strings.HasPrefix(parts[1], ".") || strings.HasPrefix(parts[1], "@") {
		return movePlan{}, invalidRecyclePath("该位置不建议删除，如确需删除，请前往文件管理器中操作")
	}
	for _, part := range parts {
		if part == ".@#local" {
			return movePlan{}, invalidRecyclePath("该位置不建议删除，如确需删除，请前往文件管理器中操作")
		}
	}

	if err := checkNoSymlinkAncestors(volume, parts[:len(parts)-1]); err != nil {
		return movePlan{}, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return movePlan{}, invalidRecyclePath("路径不存在")
		}
		return movePlan{}, fmt.Errorf("读取路径失败: %w", err)
	}

	userRoot := filepath.Join(volume, parts[0])
	dest := filepath.Join(userRoot, TrashRel, filepath.Join(parts[1:]...))
	return movePlan{
		source:   clean,
		userRoot: userRoot,
		dest:     dest,
		isDir:    info.IsDir(),
	}, nil
}

func (t Trash) volumeRelative(path string) (string, string, bool) {
	for _, raw := range t.Layout.Volumes {
		vol := filepath.Clean(raw)
		if path == vol {
			rel, err := filepath.Rel(vol, path)
			return vol, rel, err == nil
		}
		if strings.HasPrefix(path, vol+string(os.PathSeparator)) {
			rel, err := filepath.Rel(vol, path)
			if err == nil {
				return vol, rel, true
			}
		}
	}
	return "", "", false
}

func checkNoSymlinkAncestors(volume string, parts []string) error {
	cur := volume
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return invalidRecyclePath("路径不存在")
			}
			return fmt.Errorf("读取路径失败: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return invalidRecyclePath("路径包含符号链接或非目录中间项，禁止移至回收站")
		}
	}
	return nil
}

func ensureTrashDir(dir, userRoot string) error {
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return invalidRecyclePath("回收站目录异常，无法移至回收站")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("读取回收站目录失败: %w", err)
	}

	var missing []string
	cur := dir
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("读取回收站目录失败: %w", err)
		}
		missing = append(missing, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建回收站目录失败: %w", err)
	}
	var owner *syscall.Stat_t
	if info, err := os.Stat(userRoot); err == nil {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			owner = stat
		}
	}
	if owner != nil && os.Geteuid() == 0 {
		for _, p := range missing {
			if err := os.Lchown(p, int(owner.Uid), int(owner.Gid)); err != nil {
				return fmt.Errorf("设置回收站目录归属失败: %w", err)
			}
		}
	}
	return nil
}

func uniqueTrashDest(dest string, isDir bool) string {
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return dest
	}
	dir := filepath.Dir(dest)
	base := filepath.Base(dest)
	ext := ""
	name := base
	if !isDir {
		ext = filepath.Ext(base)
		name = strings.TrimSuffix(base, ext)
	}
	for i := 1; ; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

func invalidRecyclePath(message string) error {
	return &model.InvalidError{Message: message}
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
