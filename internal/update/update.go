// Package update 通过 GitHub Releases 检查是否有新版本。
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultRepository 是更新检查使用的 GitHub 仓库。
	DefaultRepository = "Mrkinte/Cleaner"

	// 正常响应只有几 KB，异常响应不能无限读入内存。
	maxResponseBytes = 512 * 1024
	maxNotesLength   = 8000

	cacheDuration   = 30 * time.Minute
	forceInterval   = time.Minute
	failureInterval = time.Minute
	requestTimeout  = 8 * time.Second
)

// Result 是一次更新检查的结果。
type Result struct {
	CurrentVersion  string     `json:"currentVersion"`
	LatestVersion   string     `json:"latestVersion"`
	UpdateAvailable bool       `json:"updateAvailable"`
	IsPrerelease    bool       `json:"isPrerelease"`
	PublishedAt     *time.Time `json:"publishedAt"`
	ReleaseNotes    string     `json:"releaseNotes"`
	ReleaseURL      string     `json:"releaseUrl"`
	CheckedAt       time.Time  `json:"checkedAt"`
}

// Service 负责查询 GitHub 最新 Release 并做短期缓存。
type Service struct {
	Version    string
	Repository string
	Client     *http.Client

	// apiBase 仅用于测试替换，默认 GitHub API。
	apiBase string

	mu          sync.Mutex
	cached      *Result
	fetchedAt   time.Time
	lastFailure string
	failedAt    time.Time
}

// New 创建更新检查服务。
func New(version string) *Service {
	return &Service{
		Version:    version,
		Repository: DefaultRepository,
		Client:     &http.Client{Timeout: requestTimeout},
		apiBase:    "https://api.github.com",
	}
}

// Check 返回最新版本信息。force 为 true 时绕过缓存，但仍保留一分钟最小间隔。
func (s *Service) Check(ctx context.Context, force bool) (*Result, error) {
	if result := s.fresh(force); result != nil {
		return result, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if result := s.fresh(force); result != nil {
		return result, nil
	}

	// 网络不通时短时间内复用失败结果，避免每次打开页面都等超时。
	if !force && s.lastFailure != "" && time.Since(s.failedAt) < failureInterval {
		return nil, errors.New(s.lastFailure)
	}

	result, err := s.fetch(ctx)
	if err != nil {
		s.lastFailure = err.Error()
		s.failedAt = time.Now()
		return nil, err
	}

	s.lastFailure = ""
	s.cached = result
	s.fetchedAt = result.CheckedAt
	return result, nil
}

func (s *Service) fresh(force bool) *Result {
	if s.cached == nil {
		return nil
	}
	age := time.Since(s.fetchedAt)
	if force {
		if age < forceInterval {
			return s.cached
		}
		return nil
	}
	if age < cacheDuration {
		return s.cached
	}
	return nil
}

type githubRelease struct {
	TagName     string     `json:"tag_name"`
	Body        string     `json:"body"`
	Prerelease  bool       `json:"prerelease"`
	PublishedAt *time.Time `json:"published_at"`
	HTMLURL     string     `json:"html_url"`
}

func (s *Service) fetch(ctx context.Context) (*Result, error) {
	owner, repository, err := s.resolveRepository()
	if err != nil {
		return nil, err
	}

	base := s.apiBase
	if base == "" {
		base = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest",
		strings.TrimRight(base, "/"),
		url.PathEscape(owner),
		url.PathEscape(repository),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cleaner-update-check")
	req.Header.Set("Accept", "application/vnd.github+json")

	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: requestTimeout}
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("连接 GitHub 超时，请检查网络")
		}
		return nil, errors.New("无法连接 GitHub，请检查网络")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case http.StatusNotFound:
			return nil, errors.New("未找到 GitHub 仓库或尚未发布 Release")
		case http.StatusForbidden, http.StatusTooManyRequests:
			return nil, errors.New("GitHub 请求过于频繁，请稍后再试")
		default:
			return nil, fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, errors.New("读取更新信息失败")
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("更新信息异常，已放弃解析")
	}

	var release githubRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, errors.New("更新信息格式不正确")
	}
	if release.TagName == "" {
		return nil, errors.New("更新信息缺少版本号")
	}

	latest, ok := parseReleaseVersion(release.TagName)
	if !ok {
		return nil, errors.New("更新版本号无法识别")
	}

	// 本地版本没有可解析的数字段（如 dev）时，任何 Release 都视为更新。
	available := true
	if current, ok := parseReleaseVersion(s.Version); ok {
		available = latest.Compare(current) > 0
	}

	releaseURL := release.HTMLURL
	if releaseURL == "" {
		releaseURL = fmt.Sprintf("https://github.com/%s/%s/releases/tag/%s",
			url.PathEscape(owner),
			url.PathEscape(repository),
			url.PathEscape(release.TagName),
		)
	}

	return &Result{
		CurrentVersion:  s.Version,
		LatestVersion:   normalizeTag(release.TagName),
		UpdateAvailable: available,
		IsPrerelease:    release.Prerelease,
		PublishedAt:     release.PublishedAt,
		ReleaseNotes:    truncateNotes(release.Body),
		ReleaseURL:      releaseURL,
		CheckedAt:       time.Now(),
	}, nil
}

func (s *Service) resolveRepository() (string, string, error) {
	configured := strings.TrimSpace(s.Repository)
	if configured == "" {
		configured = DefaultRepository
	}

	parts := strings.Split(configured, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", errors.New("GitHub 仓库配置无效，应为 owner/repo")
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

type releaseVersion struct {
	major int
	minor int
	patch int
}

func (v releaseVersion) Compare(other releaseVersion) int {
	if v.major != other.major {
		return v.major - other.major
	}
	if v.minor != other.minor {
		return v.minor - other.minor
	}
	return v.patch - other.patch
}

// parseReleaseVersion 只比较版本号前缀的数字段，忽略 v 前缀与 -dev、+hash 后缀。
func parseReleaseVersion(value string) (releaseVersion, bool) {
	core := strings.TrimSpace(value)
	core = strings.TrimPrefix(strings.TrimPrefix(core, "v"), "V")
	if core == "" {
		return releaseVersion{}, false
	}

	if cut := strings.IndexAny(core, "-+"); cut >= 0 {
		core = core[:cut]
	}

	parts := strings.Split(core, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return releaseVersion{}, false
	}

	numbers := make([]int, len(parts))
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return releaseVersion{}, false
		}
		numbers[i] = number
	}

	version := releaseVersion{}
	if len(numbers) > 0 {
		version.major = numbers[0]
	}
	if len(numbers) > 1 {
		version.minor = numbers[1]
	}
	if len(numbers) > 2 {
		version.patch = numbers[2]
	}
	return version, true
}

func normalizeTag(tag string) string {
	trimmed := strings.TrimSpace(tag)
	return strings.TrimPrefix(strings.TrimPrefix(trimmed, "v"), "V")
}

func truncateNotes(notes string) string {
	trimmed := strings.TrimSpace(notes)
	runes := []rune(trimmed)
	if len(runes) <= maxNotesLength {
		return trimmed
	}
	return string(runes[:maxNotesLength]) + "…"
}
