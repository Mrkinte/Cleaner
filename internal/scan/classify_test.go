package scan

import (
	"context"
	"errors"
	"testing"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

func TestClassifyPriority(t *testing.T) {
	cases := []struct {
		name string
		ev   Evidence
		want model.Risk
	}{
		{
			name: "白名单优先于已安装",
			ev:   Evidence{Whitelisted: true, Installed: true},
			want: model.RiskForbidden,
		},
		{
			name: "已安装优先于进程存活",
			ev:   Evidence{Installed: true, PidAlive: true, Pid: 42},
			want: model.RiskForbidden,
		},
		{
			name: "进程存活降级为人工确认",
			ev:   Evidence{PidAlive: true, Pid: 42},
			want: model.RiskReview,
		},
		{
			name: "仅占用端口",
			ev:   Evidence{Ports: []int{8080}},
			want: model.RiskReview,
		},
		{
			name: "仅存在 systemd 单元",
			ev:   Evidence{SystemdUnit: "foo.service"},
			want: model.RiskReview,
		},
		{
			name: "仅存在同名容器",
			ev:   Evidence{DockerContainer: "foo"},
			want: model.RiskReview,
		},
		{
			name: "无任何在用迹象",
			ev:   Evidence{},
			want: model.RiskSafe,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reasons := Classify(tc.ev)
			if got != tc.want {
				t.Fatalf("期望 %s，实际 %s", tc.want, got)
			}
			if len(reasons) == 0 {
				t.Fatal("必须给出判定理由")
			}
		})
	}
}

type fakeSource struct {
	name string
	apps []model.InstalledApp
	err  error
}

func (f fakeSource) Name() string { return f.name }

func (f fakeSource) List(context.Context) ([]model.InstalledApp, error) {
	return f.apps, f.err
}

func TestLoadInstalledFallback(t *testing.T) {
	s := &Scanner{
		Sources: []fnos.InstalledSource{
			fakeSource{name: "primary", err: errors.New("权限不足")},
			fakeSource{name: "fallback", apps: []model.InstalledApp{{Name: "demo"}}},
		},
	}

	apps, source, err := s.LoadInstalled(context.Background())
	if err != nil {
		t.Fatalf("期望降级成功，实际: %v", err)
	}
	if source != "fallback" {
		t.Fatalf("期望来源 fallback，实际 %s", source)
	}
	if len(apps) != 1 || apps[0].Name != "demo" {
		t.Fatalf("清单内容错误: %+v", apps)
	}
}

func TestClassifyAppUser(t *testing.T) {
	cases := []struct {
		name string
		ev   fnos.AppAccountEvidence
		want model.Risk
	}{
		{
			name: "白名单优先于已安装",
			ev:   fnos.AppAccountEvidence{Whitelisted: true, Protected: true},
			want: model.RiskForbidden,
		},
		{
			name: "已安装应用声明保护",
			ev:   fnos.AppAccountEvidence{Protected: true, RunningPID: 42},
			want: model.RiskForbidden,
		},
		{
			name: "官方应用用户保留",
			ev:   fnos.AppAccountEvidence{Official: true},
			want: model.RiskForbidden,
		},
		{
			name: "进程存活降级为人工确认",
			ev:   fnos.AppAccountEvidence{RunningPID: 42},
			want: model.RiskReview,
		},
		{
			name: "仍拥有残留目录",
			ev:   fnos.AppAccountEvidence{OwnedPaths: []string{"/vol1/@appdata/com.aurora.notes"}},
			want: model.RiskReview,
		},
		{
			name: "主目录仍有内容",
			ev:   fnos.AppAccountEvidence{HomeEntries: 2},
			want: model.RiskReview,
		},
		{
			name: "同名组仍被使用",
			ev:   fnos.AppAccountEvidence{GroupInUse: true},
			want: model.RiskReview,
		},
		{
			name: "同名组仍包含其他成员",
			ev:   fnos.AppAccountEvidence{GroupMembers: []string{"other"}},
			want: model.RiskReview,
		},
		{
			name: "无任何在用迹象",
			ev:   fnos.AppAccountEvidence{},
			want: model.RiskSafe,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reasons := ClassifyAppUser(tc.ev)
			if got != tc.want {
				t.Fatalf("期望 %s，实际 %s", tc.want, got)
			}
			if len(reasons) == 0 {
				t.Fatal("必须给出判定理由")
			}
		})
	}
}

func TestLoadInstalledAllFail(t *testing.T) {
	s := &Scanner{
		Sources: []fnos.InstalledSource{
			fakeSource{name: "primary", err: errors.New("失败")},
		},
	}

	if _, _, err := s.LoadInstalled(context.Background()); err == nil {
		t.Fatal("全部来源失败时必须返回错误，以便上层降级为禁止判定")
	}
}
