// Package config 负责运行配置的加载与默认值。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const (
	DefaultListen  = "127.0.0.1:9090"
	DefaultDataDir = "/var/lib/cleaner"
)

// Config 是 cleaner 的运行时配置。
type Config struct {
	Listen string `json:"listen"`
	// DataDir 存放扫描结果、隔离区索引与日志。
	DataDir string `json:"dataDir"`
	// TrashRetentionDays 回收站自动清理的保留天数。
	TrashRetentionDays int `json:"trashRetentionDays"`
	// TrashAutoPurge 开启后按保留天数自动清空回收站。
	TrashAutoPurge bool `json:"trashAutoPurge"`
	// QuarantineDays 隔离区自动过期天数。
	QuarantineDays int `json:"quarantineDays"`
	// Whitelist 永不删除的应用名或目录名。
	Whitelist []string `json:"whitelist"`
	// PrimaryColor 前端自定义主题色，空值使用 NaiveUI 默认主题色。
	PrimaryColor string `json:"primaryColor"`
}

// Default 返回内置默认配置。
func Default() Config {
	return Config{
		Listen:             DefaultListen,
		DataDir:            DefaultDataDir,
		TrashRetentionDays: 30,
		TrashAutoPurge:     false,
		QuarantineDays:     7,
		Whitelist: []string{
			"docker",
			"thumb",
			"@appcenter",
			"@apptemp",
			"appcenter-downloads",
		},
	}
}

// Holder 持有可在运行期替换的配置。
type Holder struct {
	mu  sync.RWMutex
	cfg Config
}

// NewHolder 用给定配置构造 Holder。
func NewHolder(cfg Config) *Holder {
	return &Holder{cfg: cfg}
}

// Get 返回当前配置快照。
func (h *Holder) Get() Config {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg
}

// Set 替换当前配置。
func (h *Holder) Set(cfg Config) {
	h.mu.Lock()
	h.cfg = cfg
	h.mu.Unlock()
}

// Load 从指定路径加载配置，路径为空或文件不存在时返回默认配置。
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// ScansDir 返回扫描结果目录。
func (c Config) ScansDir() string {
	return filepath.Join(c.DataDir, "scans")
}

// DefaultPath 返回配置文件默认位置。
func (c Config) DefaultPath() string {
	return filepath.Join(c.DataDir, "config.json")
}

// Save 原子写入配置文件。
func (c Config) Save(path string) error {
	if path == "" {
		path = c.DefaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// WhitelistSet 把白名单转成集合。
func (c Config) WhitelistSet() map[string]struct{} {
	set := make(map[string]struct{}, len(c.Whitelist))
	for _, w := range c.Whitelist {
		set[w] = struct{}{}
	}
	return set
}
