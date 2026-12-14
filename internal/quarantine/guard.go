package quarantine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrOutsideRoots 表示目标不在任何受管目录内。
	ErrOutsideRoots = errors.New("路径不在受管目录内")
	// ErrIsRoot 表示目标是受管根本身，拒绝处理。
	ErrIsRoot = errors.New("拒绝处理受管根目录本身")
	// ErrNotDir 表示目标不是目录。
	ErrNotDir = errors.New("目标不是目录")
	// ErrSymlink 表示目标是符号链接。
	ErrSymlink = errors.New("拒绝处理符号链接")
	// ErrNotFound 表示目标不存在。
	ErrNotFound = errors.New("目标不存在")
	// ErrTraversal 表示路径包含上跳片段。
	ErrTraversal = errors.New("路径包含上跳片段")
)

// Guard 是删除前的最后一道防线，只做静态路径校验。
// 业务语义由扫描层负责，两层都通过才会真正移动。
type Guard struct {
	Roots []string
}

// Validate 校验一个路径是否允许进入隔离流程。
func (g Guard) Validate(path string) error {
	if err := g.Check(path); err != nil {
		return err
	}

	clean := filepath.Clean(path)
	info, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	if !info.IsDir() {
		return ErrNotDir
	}
	return nil
}

// Check 只做静态路径校验，不访问文件系统，用于还原前判断目标位置。
func (g Guard) Check(path string) error {
	if path == "" || !filepath.IsAbs(path) {
		return fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("%w: %s", ErrTraversal, path)
	}

	clean := filepath.Clean(path)
	if clean == "/" {
		return ErrIsRoot
	}

	for _, root := range g.Roots {
		r := filepath.Clean(root)
		if clean == r {
			return ErrIsRoot
		}
		if strings.HasPrefix(clean, r+string(os.PathSeparator)) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrOutsideRoots, clean)
}
