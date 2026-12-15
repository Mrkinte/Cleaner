package scan

import (
	"testing"

	"github.com/mrkinte/cleaner/internal/config"
)

// 白名单必须在每次扫描时重新取值，不能固化在 Scanner 里。
func TestWhitelistHotReload(t *testing.T) {
	holder := config.NewHolder(config.Config{Whitelist: []string{"keep"}})
	scanner := &Scanner{Whitelist: func() map[string]struct{} { return holder.Get().WhitelistSet() }}

	if _, ok := scanner.whitelist()["demo"]; ok {
		t.Fatal("demo 不应命中白名单")
	}

	holder.Set(config.Config{Whitelist: []string{"demo"}})

	if _, ok := scanner.whitelist()["demo"]; !ok {
		t.Fatal("配置更新后 scanner 未读到新白名单")
	}
	if _, ok := scanner.whitelist()["keep"]; ok {
		t.Fatal("旧白名单仍然生效")
	}
}
