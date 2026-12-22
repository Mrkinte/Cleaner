package scan

import (
	"strings"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

// buildDockerResources 把 Docker 快照转换为带风险等级的候选资源。
// 数据卷一律标记为 forbidden。
func buildDockerResources(snap fnos.Snapshot) []model.DockerResource {
	usedImages := collectUsedImages(snap)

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
		case isImageUsed(usedImages, name, img.ID):
			risk = model.RiskForbidden
			reasons = []string{"存在容器引用该镜像"}
		case dangling:
			risk = model.RiskSafe
			reasons = []string{"悬空镜像，无标签引用"}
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

func collectUsedImages(snap fnos.Snapshot) map[string]struct{} {
	used := make(map[string]struct{}, len(snap.Containers)*2)
	for _, c := range snap.Containers {
		ref := strings.TrimSpace(c.Image)
		if ref == "" {
			continue
		}
		used[ref] = struct{}{}
		if _, digest, ok := strings.Cut(ref, "@"); ok && digest != "" {
			used[digest] = struct{}{}
		}
		if normalized := normalizeImageRef(ref); normalized != "" {
			used[normalized] = struct{}{}
		}
	}

	for _, img := range snap.Images {
		if imageReferenced(used, img) {
			used[img.ID] = struct{}{}
		}
	}
	return used
}

func imageReferenced(used map[string]struct{}, img fnos.Image) bool {
	name := img.Repository + ":" + img.Tag
	if _, ok := used[name]; ok {
		return true
	}
	if normalized := normalizeImageRef(name); normalized != "" {
		if _, ok := used[normalized]; ok {
			return true
		}
	}
	return digestReferenced(used, img.Digest) || idReferenced(used, img.ID)
}

func digestReferenced(used map[string]struct{}, digest string) bool {
	digest = strings.TrimSpace(digest)
	if digest == "" || digest == "<none>" {
		return false
	}
	if _, ok := used[digest]; ok {
		return true
	}
	if !strings.HasPrefix(digest, "sha256:") {
		if _, ok := used["sha256:"+digest]; ok {
			return true
		}
	}
	return false
}

func idReferenced(used map[string]struct{}, id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if len(id) < 12 {
		return false
	}
	for ref := range used {
		candidate := strings.TrimPrefix(strings.ToLower(ref), "sha256:")
		if len(candidate) < 12 || !isHexID(candidate) {
			continue
		}
		if strings.HasPrefix(id, candidate) || strings.HasPrefix(candidate, id) {
			return true
		}
	}
	return false
}

func isHexID(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func isImageUsed(used map[string]struct{}, name, id string) bool {
	if _, ok := used[name]; ok {
		return true
	}
	if normalized := normalizeImageRef(name); normalized != "" {
		if _, ok := used[normalized]; ok {
			return true
		}
	}
	if _, ok := used[id]; ok {
		return true
	}
	return false
}

func normalizeImageRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "@") {
		return ref
	}
	if host, path := splitRegistry(ref); isDockerHubHost(host) {
		ref = strings.TrimPrefix(path, "library/")
	}
	last := ref
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		last = ref[i+1:]
	}
	if !strings.Contains(last, ":") {
		ref += ":latest"
	}
	return ref
}

func splitRegistry(ref string) (host, path string) {
	i := strings.Index(ref, "/")
	if i < 0 {
		return "", ref
	}
	first := ref[:i]
	if strings.ContainsAny(first, ".:") || first == "localhost" {
		return first, ref[i+1:]
	}
	return "", ref
}

func isDockerHubHost(host string) bool {
	switch strings.ToLower(host) {
	case "docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		return true
	default:
		return false
	}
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
