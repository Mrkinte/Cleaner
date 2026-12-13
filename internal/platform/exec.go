// Package platform 封装命令执行与文件系统探测。
package platform

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// DefaultTimeout 是单条外部命令的默认超时。
const DefaultTimeout = 20 * time.Second

// Runner 执行宿主机上的外部命令。
type Runner struct {
	Timeout time.Duration
}

// NewRunner 构造带默认超时的执行器。
func NewRunner() Runner {
	return Runner{Timeout: DefaultTimeout}
}

// Run 执行命令并返回去除首尾空白的标准输出。
func (r Runner) Run(ctx context.Context, name string, args ...string) (string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return stdout.String(), &CommandError{
			Name:   name,
			Args:   args,
			Stderr: strings.TrimSpace(stderr.String()),
			Err:    err,
		}
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Available 判断命令是否存在于 PATH 中。
func Available(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// CommandError 携带命令名、参数与 stderr。
type CommandError struct {
	Name   string
	Args   []string
	Stderr string
	Err    error
}

func (e *CommandError) Error() string {
	cmdline := e.Name
	if len(e.Args) > 0 {
		cmdline += " " + strings.Join(e.Args, " ")
	}
	if e.Stderr != "" {
		return fmt.Sprintf("%s: %s", cmdline, e.Stderr)
	}
	return fmt.Sprintf("%s: %v", cmdline, e.Err)
}

func (e *CommandError) Unwrap() error { return e.Err }
