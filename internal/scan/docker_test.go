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
