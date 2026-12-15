package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefault(t *testing.T) {
	cfg := Default()
	if cfg.Listen != "127.0.0.1:9090" {
		t.Fatalf("Listen = %q", cfg.Listen)
	}
	if cfg.DataDir != "/var/lib/cleaner" {
		t.Fatalf("DataDir = %q", cfg.DataDir)
	}
	if cfg.TrashRetentionDays != 30 || cfg.QuarantineDays != 7 {
		t.Fatalf("保留天数异常: %+v", cfg)
	}
	if cfg.TrashAutoPurge {
		t.Fatal("回收站自动清理默认应关闭")
	}
	if _, ok := cfg.WhitelistSet()["docker"]; !ok {
		t.Fatalf("内置白名单缺少 docker: %v", cfg.Whitelist)
	}
}

func TestLoadMissingUsesDefault(t *testing.T) {
	cases := []string{"", filepath.Join(t.TempDir(), "absent.json")}
	for _, path := range cases {
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%q) 失败: %v", path, err)
		}
		if cfg.Listen != DefaultListen || cfg.DataDir != DefaultDataDir {
			t.Fatalf("Load(%q) 未返回默认配置: %+v", path, cfg)
		}
	}
}

func TestLoadMergesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"trashRetentionDays":3,"whitelist":["keep"]}`), 0o640); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if cfg.TrashRetentionDays != 3 {
		t.Fatalf("自定义字段未生效: %+v", cfg)
	}
	if cfg.Listen != DefaultListen || cfg.QuarantineDays != 7 {
		t.Fatalf("缺失字段未回退默认值: %+v", cfg)
	}
	if _, ok := cfg.WhitelistSet()["keep"]; !ok {
		t.Fatalf("白名单未替换: %v", cfg.Whitelist)
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	cfg := Default()
	cfg.TrashRetentionDays = 15
	cfg.PrimaryColor = "#0D9488"

	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if loaded.TrashRetentionDays != 15 || loaded.PrimaryColor != "#0D9488" {
		t.Fatalf("读写不一致: %+v", loaded)
	}
}

func TestPaths(t *testing.T) {
	cfg := Config{DataDir: "/var/lib/cleaner"}
	if got := cfg.ScansDir(); got != "/var/lib/cleaner/scans" {
		t.Fatalf("ScansDir = %q", got)
	}
	if got := cfg.DefaultPath(); got != "/var/lib/cleaner/config.json" {
		t.Fatalf("DefaultPath = %q", got)
	}
}
