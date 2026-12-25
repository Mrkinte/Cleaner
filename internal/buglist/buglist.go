// Package buglist 从 AtomGit 仓库拉取已排期的问题清单。
package buglist

import (
	"context"
	"encoding/xml"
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
	// DefaultRepository 是存放清单的 AtomGit 仓库。
	DefaultRepository = "marjin/UpdateServer"
	// defaultFileName 是仓库中的清单文件名。
	defaultFileName = "cleaner-bug.xml"

	apiBaseDefault = "https://api.atomgit.com"
	rawAPIPrefix   = "/api/v5/repos"

	cacheDuration    = 30 * time.Minute
	failureInterval  = time.Minute
	requestTimeout   = 8 * time.Second
	maxResponseBytes = 512 * 1024
	maxItems         = 200
)

// 问题状态取值。
const (
	StatusPlanned = "planned"
	StatusFixing  = "fixing"
	StatusPending = "pending"
	StatusFixed   = "fixed"
)

// Item 是清单中的一条问题。
type Item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	FixedIn string `json:"fixedIn,omitempty"`
	Issue   int    `json:"issue,omitempty"`
}

// Report 是一次清单查询的结果。
// Available 为 false 表示从未成功拉取过；Stale 为 true 表示当前展示的是缓存的旧结果。
type Report struct {
	Items     []Item `json:"items"`
	Available bool   `json:"available"`
	Stale     bool   `json:"stale"`
}

// Service 负责拉取并缓存问题清单。
type Service struct {
	Repository string
	Client     *http.Client

	// apiBase 仅用于测试替换。
	apiBase string

	mu          sync.Mutex
	cached      *Report
	fetchedAt   time.Time
	lastFailure string
	failedAt    time.Time
}

// New 创建问题清单服务。
func New() *Service {
	return &Service{
		Repository: DefaultRepository,
		Client:     &http.Client{Timeout: requestTimeout},
	}
}

// List 返回问题清单；拉取失败时回退到最近一次成功结果。
func (s *Service) List(ctx context.Context) Report {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cached != nil && time.Since(s.fetchedAt) < cacheDuration {
		return *s.cached
	}
	if s.lastFailure != "" && time.Since(s.failedAt) < failureInterval {
		return s.fallback()
	}

	items, err := s.fetch(ctx)
	if err != nil {
		s.lastFailure = err.Error()
		s.failedAt = time.Now()
		return s.fallback()
	}

	report := &Report{Items: items, Available: true}
	s.lastFailure = ""
	s.cached = report
	s.fetchedAt = time.Now()
	return *report
}

func (s *Service) fallback() Report {
	if s.cached != nil {
		return Report{Items: s.cached.Items, Available: true, Stale: true}
	}
	return Report{Items: []Item{}, Available: false}
}

func (s *Service) fetch(ctx context.Context) ([]Item, error) {
	endpoint, err := s.sourceURL()
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cleaner-bug-list")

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
			return nil, errors.New("连接 AtomGit 超时")
		}
		return nil, errors.New("无法连接 AtomGit")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("AtomGit 返回 %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, errors.New("读取 BUG 清单失败")
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("BUG 清单过大")
	}
	return parse(body)
}

func (s *Service) sourceURL() (string, error) {
	repository := strings.TrimSpace(s.Repository)
	if repository == "" {
		repository = DefaultRepository
	}
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", errors.New("AtomGit 仓库配置无效，应为 owner/repo")
	}

	base := strings.TrimSpace(s.apiBase)
	if base == "" {
		base = apiBaseDefault
	}
	return fmt.Sprintf("%s%s/%s/%s/raw/%s",
		strings.TrimRight(base, "/"),
		rawAPIPrefix,
		url.PathEscape(strings.TrimSpace(parts[0])),
		url.PathEscape(strings.TrimSpace(parts[1])),
		url.PathEscape(defaultFileName),
	), nil
}

type xmlDocument struct {
	XMLName xml.Name `xml:"bugs"`
	Bugs    []xmlBug `xml:"bug"`
}

type xmlBug struct {
	ID      string `xml:"id,attr"`
	Status  string `xml:"status,attr"`
	FixedIn string `xml:"fixedIn,attr"`
	Title   string `xml:"title"`
	Issue   string `xml:"issue"`
}

func parse(body []byte) ([]Item, error) {
	var doc xmlDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("BUG 清单格式不正确")
	}

	items := make([]Item, 0, len(doc.Bugs))
	for _, raw := range doc.Bugs {
		item, ok := normalize(raw)
		if !ok {
			continue
		}
		items = append(items, item)
		if len(items) >= maxItems {
			break
		}
	}
	return items, nil
}

func normalize(raw xmlBug) (Item, bool) {
	title := strings.TrimSpace(raw.Title)
	if title == "" {
		return Item{}, false
	}

	item := Item{
		ID:      strings.TrimSpace(raw.ID),
		Title:   title,
		Status:  normalizeStatus(raw.Status),
		FixedIn: strings.TrimSpace(raw.FixedIn),
	}
	if issue, err := strconv.Atoi(strings.TrimSpace(raw.Issue)); err == nil && issue > 0 {
		item.Issue = issue
	}
	return item, true
}

func normalizeStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case StatusFixing:
		return StatusFixing
	case StatusPending:
		return StatusPending
	case StatusFixed:
		return StatusFixed
	default:
		return StatusPlanned
	}
}
