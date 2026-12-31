package scan

import (
	"strings"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

// Evidence 是判定一个应用目录归属所需的全部证据。
type Evidence struct {
	Installed       bool
	Whitelisted     bool
	Pid             int
	PidAlive        bool
	Ports           []int
	SystemdUnit     string
	DockerContainer string
}

// Classify 依据证据链给出风险等级与判定理由。
// 顺序从严到宽，命中任一在用迹象即降级为人工确认。
func Classify(ev Evidence) (model.Risk, []string) {
	if ev.Whitelisted {
		return model.RiskForbidden, []string{"命中内置白名单"}
	}
	if ev.Installed {
		return model.RiskForbidden, []string{"应用中心显示该应用仍已安装"}
	}

	var reasons []string
	if ev.PidAlive {
		reasons = append(reasons, "进程仍在运行 (PID "+itoa(ev.Pid)+")")
	}
	if len(ev.Ports) > 0 {
		reasons = append(reasons, "进程占用端口 "+joinInts(ev.Ports))
	}
	if ev.SystemdUnit != "" {
		reasons = append(reasons, "存在 systemd 单元 "+ev.SystemdUnit)
	}
	if ev.DockerContainer != "" {
		reasons = append(reasons, "存在同名容器 "+ev.DockerContainer)
	}

	if len(reasons) > 0 {
		return model.RiskReview, reasons
	}
	return model.RiskSafe, []string{"未安装且无任何活动迹象"}
}

// ClassifyAppUser 依据证据判定应用用户的风险等级与理由。
func ClassifyAppUser(ev fnos.AppAccountEvidence) (model.Risk, []string) {
	if ev.Whitelisted {
		return model.RiskForbidden, []string{"命中白名单"}
	}
	if ev.Protected {
		return model.RiskForbidden, []string{"已安装应用仍在使用该用户"}
	}
	if ev.Official {
		return model.RiskForbidden, []string{"官方应用用户，暂不处理"}
	}

	var reasons []string
	if ev.RunningPID > 0 {
		reasons = append(reasons, "进程仍在运行 (PID "+itoa(ev.RunningPID)+")")
	}
	if ev.HomeEntries > 0 {
		reasons = append(reasons, "主目录仍有内容")
	}
	if len(ev.OwnedPaths) > 0 {
		reasons = append(reasons, "仍拥有残留目录 "+ev.OwnedPaths[0])
	}
	if ev.GroupInUse {
		reasons = append(reasons, "同名组仍被其他用户使用")
	}
	if len(ev.GroupMembers) > 0 {
		reasons = append(reasons, "同名组仍包含其他成员 "+strings.Join(ev.GroupMembers, ", "))
	}
	if len(reasons) > 0 {
		return model.RiskReview, reasons
	}
	return model.RiskSafe, []string{"未安装且无任何活动迹象"}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func joinInts(vs []int) string {
	out := ""
	for i, v := range vs {
		if i > 0 {
			out += ", "
		}
		out += itoa(v)
	}
	return out
}
