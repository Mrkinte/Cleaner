package privsep

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/mrkinte/cleaner/internal/quarantine"
)

// 方法名。每个连接处理一条请求，响应为若干帧。
const (
	MethodSystem        = "system.info"
	MethodInstalled     = "apps.installed"
	MethodScan          = "scan.run"
	MethodJunkScan      = "junk.scan"
	MethodJunkDelete    = "junk.delete"
	MethodTrashPaths    = "trash.purge_paths"
	MethodTrashExpired  = "trash.purge_expired"
	MethodDockerInspect = "docker.inspect"
	MethodDockerPrune   = "docker.prune"
	MethodPlan          = "quarantine.plan"
	MethodMove          = "quarantine.move"
	MethodRestore       = "quarantine.restore"
	MethodPurge         = "quarantine.purge"
)

// 响应帧类型。
const (
	FrameProgress = "progress"
	FrameEntry    = "entry"
	FrameResult   = "result"
	FrameError    = "error"
)

// 错误分类，供 HTTP 层映射状态码。
const (
	CodeInvalid     = "invalid"
	CodeUnavailable = "unavailable"
	CodeInternal    = "internal"
)

// Request 是一条调用请求。
type Request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Frame 是响应流中的一帧。
type Frame struct {
	Type     string            `json:"type"`
	Progress *Progress         `json:"progress,omitempty"`
	Index    int               `json:"index,omitempty"`
	Entry    *quarantine.Entry `json:"entry,omitempty"`
	Result   json.RawMessage   `json:"result,omitempty"`
	Code     string            `json:"code,omitempty"`
	Message  string            `json:"message,omitempty"`
}

type scanParams struct {
	Whitelist []string `json:"whitelist,omitempty"`
}

type junkDeleteParams struct {
	Paths  []string `json:"paths"`
	DryRun bool     `json:"dryRun"`
}

type trashPathsParams struct {
	Paths  []string `json:"paths"`
	DryRun bool     `json:"dryRun"`
}

type trashExpiredParams struct {
	Days   int       `json:"days"`
	DryRun bool      `json:"dryRun"`
	Now    time.Time `json:"now"`
}

type dockerPruneParams struct {
	Containers []string `json:"containers"`
	Images     []string `json:"images"`
	DryRun     bool     `json:"dryRun"`
}

type planParams struct {
	BatchID string              `json:"batchId"`
	Targets []quarantine.Target `json:"targets"`
}

type planResult struct {
	Entries  []quarantine.Entry   `json:"entries"`
	Problems []quarantine.Problem `json:"problems"`
}

type entriesParams struct {
	Entries []quarantine.Entry `json:"entries"`
}

// RemoteError 是特权执行器返回的错误。
type RemoteError struct {
	Code    string
	Message string
}

func (e *RemoteError) Error() string { return e.Message }

// ErrorCode 返回错误对应的分类，未知错误按内部错误处理。
func ErrorCode(err error) string {
	var remote *RemoteError
	if errors.As(err, &remote) {
		return remote.Code
	}
	if errors.Is(err, ErrUnavailable) {
		return CodeUnavailable
	}
	return CodeInternal
}
