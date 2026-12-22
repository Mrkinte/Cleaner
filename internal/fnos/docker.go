package fnos

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/mrkinte/cleaner/internal/platform"
)

// Docker 通过 CLI 采集容器、镜像与数据卷。
// 无权限时返回错误，由上层降级为告警。
type Docker struct {
	Runner platform.Runner
}

// Container 是容器的最小描述。
type Container struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
}

// Image 是镜像的最小描述。
type Image struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	Digest     string `json:"digest"`
}

// Volume 是数据卷的最小描述。
type Volume struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

// Snapshot 是一次 Docker 资源采集的结果。
type Snapshot struct {
	Containers     []Container         `json:"containers"`
	Images         []Image             `json:"images"`
	Volumes        []Volume            `json:"volumes"`
	DanglingVolume map[string]struct{} `json:"danglingVolume"`
}

// Inspect 采集容器、镜像与数据卷。
func (d Docker) Inspect(ctx context.Context) (Snapshot, error) {
	var snap Snapshot

	out, err := d.Runner.Run(ctx, "docker", "ps", "-a", "--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}")
	if err != nil {
		return snap, err
	}
	for _, line := range splitLines(out) {
		f := strings.Split(line, "\t")
		c := Container{}
		if len(f) > 0 {
			c.ID = f[0]
		}
		if len(f) > 1 {
			c.Name = f[1]
		}
		if len(f) > 2 {
			c.Image = f[2]
		}
		if len(f) > 3 {
			c.Status = f[3]
		}
		snap.Containers = append(snap.Containers, c)
	}

	out, err = d.Runner.Run(ctx, "docker", "images", "--format",
		"{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.Digest}}")
	if err != nil {
		return snap, err
	}
	for _, line := range splitLines(out) {
		f := strings.Split(line, "\t")
		img := Image{}
		if len(f) > 0 {
			img.ID = f[0]
		}
		if len(f) > 1 {
			img.Repository = f[1]
		}
		if len(f) > 2 {
			img.Tag = f[2]
		}
		if len(f) > 3 {
			img.Size = f[3]
		}
		if len(f) > 4 {
			img.Digest = f[4]
		}
		snap.Images = append(snap.Images, img)
	}

	out, err = d.Runner.Run(ctx, "docker", "volume", "ls", "--format", "{{.Name}}\t{{.Driver}}")
	if err != nil {
		return snap, err
	}
	for _, line := range splitLines(out) {
		f := strings.Split(line, "\t")
		v := Volume{}
		if len(f) > 0 {
			v.Name = f[0]
		}
		if len(f) > 1 {
			v.Driver = f[1]
		}
		snap.Volumes = append(snap.Volumes, v)
	}

	snap.DanglingVolume = make(map[string]struct{})
	out, err = d.Runner.Run(ctx, "docker", "volume", "ls", "-f", "dangling=true", "--format", "{{.Name}}")
	if err != nil {
		return snap, err
	}
	for _, line := range splitLines(out) {
		snap.DanglingVolume[line] = struct{}{}
	}

	return snap, nil
}

// PruneResult 是一次 Docker 清理的统计。
type PruneResult struct {
	Removed     int      `json:"removed"`
	Failed      int      `json:"failed"`
	FailedItems []string `json:"failedItems,omitempty"`
	DryRun      bool     `json:"dryRun"`
}

var dockerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)

// Prune 删除指定的容器与镜像。数据卷不在支持范围内，调用方无法通过此入口删除卷。
func (d Docker) Prune(ctx context.Context, containers, images []string, dryRun bool) (PruneResult, error) {
	result := PruneResult{DryRun: dryRun}

	type action struct {
		args []string
		item string
	}
	var actions []action

	for _, id := range containers {
		if !dockerIDPattern.MatchString(id) {
			result.Failed++
			result.FailedItems = append(result.FailedItems, id)
			continue
		}
		actions = append(actions, action{args: []string{"rm", "-f", id}, item: id})
	}
	for _, id := range images {
		if !dockerIDPattern.MatchString(id) {
			result.Failed++
			result.FailedItems = append(result.FailedItems, id)
			continue
		}
		actions = append(actions, action{args: []string{"rmi", id}, item: id})
	}

	if dryRun {
		result.Removed = len(actions)
		return result, nil
	}

	for _, act := range actions {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if _, err := d.Runner.Run(ctx, "docker", act.args...); err != nil {
			result.Failed++
			result.FailedItems = append(result.FailedItems, act.item)
			continue
		}
		result.Removed++
	}
	return result, nil
}

// ParseSize 把 docker 的人类可读体积转换为字节。
func ParseSize(value string) int64 {
	value = strings.TrimSpace(strings.ToUpper(value))
	if value == "" {
		return 0
	}

	// 必须按后缀长度降序匹配，否则 "1.5GB" 会被 "B" 截获。
	units := []struct {
		suffix string
		factor float64
	}{
		{"TIB", 1024 * 1024 * 1024 * 1024},
		{"GIB", 1024 * 1024 * 1024},
		{"MIB", 1024 * 1024},
		{"KIB", 1024},
		{"TB", 1e12},
		{"GB", 1e9},
		{"MB", 1e6},
		{"KB", 1e3},
		{"B", 1},
	}

	for _, unit := range units {
		if !strings.HasSuffix(value, unit.suffix) {
			continue
		}
		number := strings.TrimSpace(strings.TrimSuffix(value, unit.suffix))
		var parsed float64
		if _, err := fmt.Sscanf(number, "%f", &parsed); err != nil {
			return 0
		}
		return int64(parsed * unit.factor)
	}
	return 0
}

func splitLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}
