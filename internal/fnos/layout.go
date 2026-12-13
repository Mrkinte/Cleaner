// Package fnos 是飞牛 fnOS 的适配层。
// 与飞牛内部目录和命令相关的逻辑都收敛在本包，上层只依赖本包暴露的类型与接口。
package fnos

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// 飞牛应用数据的标准子目录，按存储空间分卷存放。
const (
	DirAppData  = "@appdata"
	DirAppMeta  = "@appmeta"
	DirAppConf  = "@appconf"
	DirAppHome  = "@apphome"
	DirAppShare = "@appshare"
)

const (
	// OfficialRoot 是飞牛自带应用的运行时根目录。
	OfficialRoot = "/usr/local/apps"
	// RuntimeRoot 是应用本体的统一落点。
	RuntimeRoot = "/var/apps"
	// TrashRel 是回收站相对用户目录的位置，实际结构为
	// /volN/<uid>/.@#local/trash/<共享名>/
	TrashRel = ".@#local/trash"
)

// 参与残留判定的应用子目录。
var appSubdirs = []string{DirAppData, DirAppMeta, DirAppConf, DirAppHome, DirAppShare}

// Root 是一个"应用目录集合"：其下每个子目录名对应一个应用名。
type Root struct {
	Path     string
	Category string
	Volume   string
	Scope    string
}

// Layout 描述当前机器上的存储空间与应用目录布局。
type Layout struct {
	Volumes []string
}

// NewLayout 探测存储空间。
func NewLayout() Layout {
	return Layout{Volumes: DetectVolumes()}
}

var volumePattern = regexp.MustCompile(`^/vol[0-9]+$`)

// DetectVolumes 返回真正被挂载的存储空间。
// 仅靠 /vol* 通配会把残留的空目录（例如未使用过的 /vol00）算进来，
// 因此优先以 /proc/mounts 为准。
func DetectVolumes() []string {
	if vols := mountedVolumes(); len(vols) > 0 {
		return vols
	}
	matches, err := filepath.Glob("/vol[0-9]*")
	if err != nil {
		return nil
	}
	sort.Strings(matches)
	return matches
}

func mountedVolumes() []string {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil
	}
	defer f.Close()

	seen := make(map[string]struct{})
	var vols []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		mountPoint := fields[1]
		if !volumePattern.MatchString(mountPoint) {
			continue
		}
		if _, ok := seen[mountPoint]; ok {
			continue
		}
		seen[mountPoint] = struct{}{}
		vols = append(vols, mountPoint)
	}
	sort.Strings(vols)
	return vols
}

// ManagedRoots 枚举所有需要扫描的目录集合。
func (l Layout) ManagedRoots() []Root {
	var roots []Root

	for _, vol := range l.Volumes {
		volume := filepath.Base(vol)
		for _, cat := range appSubdirs {
			p := filepath.Join(vol, cat)
			if isDir(p) {
				roots = append(roots, Root{Path: p, Category: cat, Volume: volume, Scope: ScopeThirdParty})
			}
		}
	}

	for _, cat := range appSubdirs {
		p := filepath.Join(OfficialRoot, cat)
		if isDir(p) {
			roots = append(roots, Root{Path: p, Category: cat, Volume: "-", Scope: ScopeOfficial})
		}
	}

	if isDir(RuntimeRoot) {
		roots = append(roots, Root{Path: RuntimeRoot, Category: "app", Volume: "-", Scope: ScopeRuntime})
	}

	return roots
}

const (
	ScopeThirdParty = "third-party"
	ScopeOfficial   = "official"
	ScopeRuntime    = "runtime"
)

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
