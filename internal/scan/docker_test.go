package scan

import (
	"reflect"
	"testing"

	"github.com/mrkinte/cleaner/internal/fnos"
)

// 运行中的容器、被容器引用的镜像、数据卷都不能进入可清理集合。
func TestSplitCleanable(t *testing.T) {
	snap := fnos.Snapshot{
		Containers: []fnos.Container{
			{ID: "c-run", Name: "web", Image: "nginx:latest", Status: "Up 2 hours"},
			{ID: "c-stop", Name: "old", Image: "redis:7", Status: "Exited (0) 3 days ago"},
		},
		Images: []fnos.Image{
			{ID: "img-run", Repository: "nginx", Tag: "latest", Size: "187MB"},
			{ID: "img-stopped", Repository: "redis", Tag: "7", Size: "117MB"},
			{ID: "img-free", Repository: "alpine", Tag: "3.19", Size: "7MB"},
			{ID: "img-dangling", Repository: "<none>", Tag: "<none>", Size: "1GB"},
		},
		Volumes:        []fnos.Volume{{Name: "data", Driver: "local"}},
		DanglingVolume: map[string]struct{}{"data": {}},
	}

	containers, images := SplitCleanable(snap)

	if !reflect.DeepEqual(containers, []string{"c-stop"}) {
		t.Fatalf("可清理容器 = %v, want [c-stop]", containers)
	}
	if !reflect.DeepEqual(images, []string{"img-free", "img-dangling"}) {
		t.Fatalf("可清理镜像 = %v, want [img-free img-dangling]", images)
	}
}

// 容器引用省略 :latest、带 Docker Hub 别名或第三方仓库前缀时，仍需识别为被引用。
func TestSplitCleanableImageRefNormalization(t *testing.T) {
	snap := fnos.Snapshot{
		Containers: []fnos.Container{
			{ID: "c-emby", Name: "embyserver", Image: "xinjiawei1/emby_unlockd", Status: "Up 7 minutes"},
			{ID: "c-registry", Name: "nginx", Image: "docker.io/library/nginx:1.25", Status: "Exited (0) 1 hour ago"},
			{ID: "c-hub", Name: "redis", Image: "registry-1.docker.io/library/redis", Status: "Exited (0) 1 hour ago"},
			{ID: "c-ghcr", Name: "ghcr", Image: "ghcr.io/owner/app", Status: "Exited (0) 1 hour ago"},
			{ID: "c-private", Name: "private", Image: "registry.example.com:5000/team/app", Status: "Exited (0) 1 hour ago"},
		},
		Images: []fnos.Image{
			{ID: "img-emby", Repository: "xinjiawei1/emby_unlockd", Tag: "latest", Size: "967MB"},
			{ID: "img-nginx", Repository: "nginx", Tag: "1.25", Size: "187MB"},
			{ID: "img-redis", Repository: "redis", Tag: "latest", Size: "117MB"},
			{ID: "img-ghcr", Repository: "ghcr.io/owner/app", Tag: "latest", Size: "100MB"},
			{ID: "img-private", Repository: "registry.example.com:5000/team/app", Tag: "latest", Size: "100MB"},
			{ID: "img-free", Repository: "alpine", Tag: "3.19", Size: "7MB"},
		},
	}

	_, images := SplitCleanable(snap)

	if !reflect.DeepEqual(images, []string{"img-free"}) {
		t.Fatalf("可清理镜像 = %v, want [img-free]", images)
	}
}

// digest 引用、同一镜像的其他 tag、长/短 ID 引用都应按镜像 ID 关联为被引用。
func TestSplitCleanableDigestAndImageID(t *testing.T) {
	snap := fnos.Snapshot{
		Containers: []fnos.Container{
			{ID: "c-digest", Name: "by-digest", Image: "ghcr.io/owner/app@sha256:aaa", Status: "Exited (0) 1 hour ago"},
			{ID: "c-tag", Name: "by-tag", Image: "redis:7", Status: "Exited (0) 1 hour ago"},
			{ID: "c-id", Name: "by-id", Image: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Status: "Exited (0) 1 hour ago"},
		},
		Images: []fnos.Image{
			{ID: "111111111111", Repository: "ghcr.io/owner/app", Tag: "<none>", Size: "100MB", Digest: "sha256:aaa"},
			{ID: "222222222222", Repository: "redis", Tag: "7", Size: "117MB"},
			{ID: "222222222222", Repository: "redis", Tag: "latest", Size: "117MB"},
			{ID: "0123456789ab", Repository: "local/app", Tag: "<none>", Size: "50MB"},
			{ID: "444444444444", Repository: "alpine", Tag: "3.19", Size: "7MB"},
		},
	}

	_, images := SplitCleanable(snap)

	if !reflect.DeepEqual(images, []string{"444444444444"}) {
		t.Fatalf("可清理镜像 = %v, want [444444444444]", images)
	}
}
