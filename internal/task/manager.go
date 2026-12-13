// Package task 提供后台任务管理，调用方通过任务 ID 订阅进度。
package task

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Status 是任务状态。
type Status string

const (
	Running Status = "running"
	Done    Status = "done"
	Failed  Status = "failed"
)

// Snapshot 是任务在某一时刻的完整快照。
type Snapshot struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Status     Status    `json:"status"`
	Percent    int       `json:"percent"`
	Message    string    `json:"message"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	Result     any       `json:"result,omitempty"`
}

type entry struct {
	mu   sync.RWMutex
	snap Snapshot
	subs map[int]chan Snapshot
	seq  int
}

func (e *entry) snapshot() Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.snap
}

func (e *entry) publish(mutate func(*Snapshot)) {
	e.mu.Lock()
	mutate(&e.snap)
	snap := e.snap
	subs := make([]chan Snapshot, 0, len(e.subs))
	for _, ch := range e.subs {
		subs = append(subs, ch)
	}
	e.mu.Unlock()

	for _, ch := range subs {
		// 订阅者处理慢时丢弃中间帧，进度类数据只关心最新值。
		select {
		case ch <- snap:
		default:
		}
	}
}

// Manager 管理所有后台任务。
type Manager struct {
	mu      sync.RWMutex
	tasks   map[string]*entry
	counter atomic.Uint64
}

// NewManager 构造任务管理器。
func NewManager() *Manager {
	return &Manager{tasks: make(map[string]*entry)}
}

// Start 启动一个后台任务。run 收到的 report 用于上报百分比与描述。
func (m *Manager) Start(kind string, run func(ctx context.Context, report func(percent int, message string)) (any, error)) Snapshot {
	id := fmt.Sprintf("%s-%d", kind, m.counter.Add(1))
	e := &entry{
		snap: Snapshot{ID: id, Kind: kind, Status: Running, StartedAt: time.Now()},
		subs: make(map[int]chan Snapshot),
	}
	m.mu.Lock()
	m.tasks[id] = e
	m.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				e.publish(func(s *Snapshot) {
					s.Status = Failed
					s.Error = fmt.Sprintf("任务异常: %v", r)
					s.FinishedAt = time.Now()
					s.Percent = 100
				})
			}
		}()

		result, err := run(context.Background(), func(percent int, message string) {
			e.publish(func(s *Snapshot) {
				s.Percent = percent
				s.Message = message
			})
		})

		e.publish(func(s *Snapshot) {
			s.FinishedAt = time.Now()
			s.Percent = 100
			if err != nil {
				s.Status = Failed
				s.Error = err.Error()
				return
			}
			s.Status = Done
			s.Result = result
		})
	}()

	return e.snapshot()
}

// Get 读取任务当前快照。
func (m *Manager) Get(id string) (Snapshot, bool) {
	m.mu.RLock()
	e, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return Snapshot{}, false
	}
	return e.snapshot(), true
}

// Subscribe 订阅任务进度。返回的取消函数必须调用，否则订阅会一直挂在任务上。
func (m *Manager) Subscribe(id string) (<-chan Snapshot, func(), bool) {
	m.mu.RLock()
	e, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return nil, nil, false
	}

	e.mu.Lock()
	e.seq++
	key := e.seq
	ch := make(chan Snapshot, 8)
	e.subs[key] = ch
	e.mu.Unlock()

	ch <- e.snapshot()

	cancel := func() {
		e.mu.Lock()
		delete(e.subs, key)
		e.mu.Unlock()
	}
	return ch, cancel, true
}
