package fnos

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/mrkinte/cleaner/internal/platform"
)

var pidPattern = regexp.MustCompile(`pid=(\d+)`)

// Process 提供进程存活与端口占用探测。
type Process struct {
	Runner platform.Runner
}

// Alive 判断 PID 是否真实存活。
// app.pid 文件存在不代表进程存活，需以此二次校验。
func (p Process) Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil
}

// ReadPidFile 读取应用目录下的 app.pid，失败返回 0。
func (p Process) ReadPidFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

// PortHolders 返回 pid 到监听端口的映射。
func (p Process) PortHolders(ctx context.Context) (map[int][]int, error) {
	out, err := p.Runner.Run(ctx, "ss", "-H", "-tulnp")
	if err != nil {
		return nil, err
	}
	holders := make(map[int][]int)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		m := pidPattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pid, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		addr := fields[4]
		idx := strings.LastIndex(addr, ":")
		if idx < 0 {
			continue
		}
		port, err := strconv.Atoi(addr[idx+1:])
		if err != nil {
			continue
		}
		holders[pid] = append(holders[pid], port)
	}
	return holders, nil
}
