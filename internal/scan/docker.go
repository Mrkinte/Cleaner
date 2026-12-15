package scan

import (
	"strings"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

// buildDockerResources 把 Docker 快照转换为带风险等级的候选资源。
// 数据卷一律标记为 forbidden。
func buildDockerResources(snap fnos.Snapshot) []model.DockerResource {
	usedImages := make(map[string]struct{}, len(snap.Containers))
	for _, c := range snap.Containers {
		usedImages[c.Image] = struct{}{}
	}

	var resources []model.DockerResource

	for _, c := range snap.Containers {
		risk := model.RiskReview
		reasons := []string{"已停止的容器"}
		if strings.HasPrefix(c.Status, "Up") {
			risk = model.RiskForbidden
			reasons = []string{"容器正在运行"}
		}
		resources = append(resources, model.DockerResource{
			Kind:    model.DockerContainer,
			ID:      c.ID,
			Name:    c.Name,
			Image:   c.Image,
			Status:  c.Status,
			Risk:    risk,
			Reasons: reasons,
		})
	}

	for _, img := range snap.Images {
		name := img.Repository + ":" + img.Tag
		dangling := img.Repository == "<none>" || img.Tag == "<none>"

		risk := model.RiskReview
		reasons := []string{"无容器引用的镜像"}
		switch {
		case dangling:
			risk = model.RiskSafe
			reasons = []string{"悬空镜像，无标签引用"}
		case isImageUsed(usedImages, name, img.ID):
			risk = model.RiskForbidden
			reasons = []string{"存在容器引用该镜像"}
		}

		resources = append(resources, model.DockerResource{
			Kind:      model.DockerImage,
			ID:        img.ID,
			Name:      name,
			SizeBytes: fnos.ParseSize(img.Size),
			Risk:      risk,
			Reasons:   reasons,
		})
	}

	for _, vol := range snap.Volumes {
		_, dangling := snap.DanglingVolume[vol.Name]
		reasons := []string{"数据卷不参与自动清理"}
		if !dangling {
			reasons = append(reasons, "仍被容器使用")
		}
		resources = append(resources, model.DockerResource{
			Kind:    model.DockerVolume,
			ID:      vol.Name,
			Name:    vol.Name,
			Status:  vol.Driver,
			Risk:    model.RiskForbidden,
			Reasons: reasons,
		})
	}

	return resources
}

func isImageUsed(used map[string]struct{}, name, id string) bool {
	if _, ok := used[name]; ok {
		return true
	}
	if _, ok := used[id]; ok {
		return true
	}
	return false
}

// SplitCleanable 返回当前允许删除的容器与镜像 ID。
func SplitCleanable(snap fnos.Snapshot) (containers, images []string) {
	for _, resource := range buildDockerResources(snap) {
		if resource.Risk == model.RiskForbidden {
			continue
		}
		switch resource.Kind {
		case model.DockerContainer:
			containers = append(containers, resource.ID)
		case model.DockerImage:
			images = append(images, resource.ID)
		}
	}
	return containers, images
}
