// Package scheduler 提供进程内的周期任务调度。
package scheduler

import (
	"context"
	"log"
	"time"
)

// Job 是一个周期任务。
type Job struct {
	Name     string
	Run      func(ctx context.Context)
	Interval time.Duration
	// InitialDelay 为首次执行前的等待时间，默认 30 秒。
	InitialDelay time.Duration
}

// Scheduler 串行执行任务，避免并发清理互相干扰。
type Scheduler struct {
	Jobs []Job
}

// Start 启动调度循环，context 取消后退出。该方法阻塞，应在独立 goroutine 中调用。
func (s *Scheduler) Start(ctx context.Context) {
	for i := range s.Jobs {
		job := s.Jobs[i]
		if job.Interval <= 0 {
			job.Interval = time.Hour
		}
		if job.InitialDelay <= 0 {
			job.InitialDelay = 30 * time.Second
		}
		go runJob(ctx, job)
	}
	<-ctx.Done()
}

func runJob(ctx context.Context, job Job) {
	timer := time.NewTimer(job.InitialDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			log.Printf("scheduler: 执行 %s", job.Name)
			job.Run(ctx)
			timer.Reset(job.Interval)
		}
	}
}
