package privsep

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/quarantine"
)

// Client 通过 Unix Socket 调用特权执行器。
type Client struct {
	Socket string
}

// NewClient 构造远程执行器客户端。
func NewClient(socket string) *Client {
	return &Client{Socket: socket}
}

func (c *Client) System(ctx context.Context) (SystemInfo, error) {
	var out SystemInfo
	err := c.call(ctx, MethodSystem, nil, nil, &out)
	return out, err
}

func (c *Client) Installed(ctx context.Context) (InstalledResult, error) {
	var out InstalledResult
	err := c.call(ctx, MethodInstalled, nil, nil, &out)
	return out, err
}

func (c *Client) Scan(ctx context.Context, whitelist []string, onProgress func(Progress)) (*model.Report, error) {
	var out model.Report
	if err := c.call(ctx, MethodScan, scanParams{Whitelist: whitelist}, progressFrames(onProgress), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) JunkScan(ctx context.Context, onProgress func(Progress)) (*model.JunkReport, error) {
	var out model.JunkReport
	if err := c.call(ctx, MethodJunkScan, nil, progressFrames(onProgress), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) JunkDelete(ctx context.Context, paths []string, dryRun bool) (fnos.JunkDeleteResult, error) {
	var out fnos.JunkDeleteResult
	err := c.call(ctx, MethodJunkDelete, junkDeleteParams{Paths: paths, DryRun: dryRun}, nil, &out)
	return out, err
}

func (c *Client) DeleteAppUsers(ctx context.Context, usernames []string, whitelist []string) (fnos.UserDeleteResult, error) {
	var out fnos.UserDeleteResult
	err := c.call(ctx, MethodUsersDelete, usersDeleteParams{Usernames: usernames, Whitelist: whitelist}, nil, &out)
	return out, err
}

func (c *Client) DiskScan(ctx context.Context, root string, onProgress func(Progress)) (*model.DiskReport, error) {
	var out model.DiskReport
	params := diskScanParams{Root: root}
	if err := c.call(ctx, MethodDiskScan, params, progressFrames(onProgress), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DiskWindow(ctx context.Context, path string, depth int) (model.DiskNode, error) {
	var out model.DiskNode
	err := c.call(ctx, MethodDiskWindow, diskWindowParams{Path: path, Depth: depth}, nil, &out)
	return out, err
}

func (c *Client) DiskOverview(ctx context.Context) (model.DiskOverview, error) {
	var out model.DiskOverview
	err := c.call(ctx, MethodDiskOverview, nil, nil, &out)
	return out, err
}

func (c *Client) DiskStatus(ctx context.Context) (model.DiskStatus, error) {
	var out model.DiskStatus
	err := c.call(ctx, MethodDiskStatus, nil, nil, &out)
	return out, err
}

func (c *Client) DiskChildren(ctx context.Context, query model.DiskChildrenQuery) (model.DiskChildrenPage, error) {
	var out model.DiskChildrenPage
	err := c.call(ctx, MethodDiskChildren, query, nil, &out)
	return out, err
}

func (c *Client) DiskTypes(ctx context.Context, path string) (model.DiskTypeReport, error) {
	var out model.DiskTypeReport
	err := c.call(ctx, MethodDiskTypes, diskTypesParams{Path: path}, nil, &out)
	return out, err
}

func (c *Client) DiskTypeFiles(ctx context.Context, query model.DiskTypeFilesQuery) (model.DiskTypeFilesPage, error) {
	var out model.DiskTypeFilesPage
	err := c.call(ctx, MethodDiskTypeFiles, query, nil, &out)
	return out, err
}

func (c *Client) DiskCategories(ctx context.Context) (model.DiskCategories, error) {
	var out model.DiskCategories
	err := c.call(ctx, MethodDiskCategories, nil, nil, &out)
	return out, err
}

func (c *Client) DiskSaveCategories(ctx context.Context, categories []model.DiskCategory) (model.DiskCategories, error) {
	var out model.DiskCategories
	err := c.call(ctx, MethodDiskSaveCategory, model.DiskCategories{Categories: categories}, nil, &out)
	return out, err
}

func (c *Client) DiskClear(ctx context.Context) error {
	return c.call(ctx, MethodDiskClear, nil, nil, nil)
}

func (c *Client) DiskMoveToTrash(ctx context.Context, path string) (fnos.MoveToTrashResult, error) {
	var out fnos.MoveToTrashResult
	err := c.call(ctx, MethodDiskMoveToTrash, diskMoveToTrashParams{Path: path}, nil, &out)
	return out, err
}

func (c *Client) TargetedScan(ctx context.Context, query model.TargetedQuery, onProgress func(Progress)) (*model.TargetedReport, error) {
	var out model.TargetedReport
	if err := c.call(ctx, MethodTargetedScan, query, progressFrames(onProgress), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) TargetedMoveToTrash(ctx context.Context, paths []string) (fnos.TrashMoveResult, error) {
	var out fnos.TrashMoveResult
	err := c.call(ctx, MethodTargetedTrash, targetedTrashParams{Paths: paths}, nil, &out)
	return out, err
}

func (c *Client) TrashChildren(ctx context.Context, path string) ([]model.TrashEntry, error) {
	var out []model.TrashEntry
	err := c.call(ctx, MethodTrashChildren, trashChildrenParams{Path: path}, nil, &out)
	return out, err
}

func (c *Client) TrashPurgePaths(ctx context.Context, paths []string, dryRun bool) (fnos.PurgeResult, error) {
	var out fnos.PurgeResult
	err := c.call(ctx, MethodTrashPaths, trashPathsParams{Paths: paths, DryRun: dryRun}, nil, &out)
	return out, err
}

func (c *Client) TrashPurgeExpired(ctx context.Context, days int, dryRun bool, now time.Time) (fnos.PurgeResult, error) {
	var out fnos.PurgeResult
	err := c.call(ctx, MethodTrashExpired, trashExpiredParams{Days: days, DryRun: dryRun, Now: now}, nil, &out)
	return out, err
}

func (c *Client) DockerInspect(ctx context.Context) (fnos.Snapshot, error) {
	var out fnos.Snapshot
	err := c.call(ctx, MethodDockerInspect, nil, nil, &out)
	return out, err
}

func (c *Client) DockerPrune(ctx context.Context, containers, images []string, dryRun bool) (fnos.PruneResult, error) {
	var out fnos.PruneResult
	err := c.call(ctx, MethodDockerPrune, dockerPruneParams{
		Containers: containers,
		Images:     images,
		DryRun:     dryRun,
	}, nil, &out)
	return out, err
}

func (c *Client) Plan(ctx context.Context, batchID string, targets []quarantine.Target) ([]quarantine.Entry, []quarantine.Problem, error) {
	var out planResult
	if err := c.call(ctx, MethodPlan, planParams{BatchID: batchID, Targets: targets}, nil, &out); err != nil {
		return nil, nil, err
	}
	return out.Entries, out.Problems, nil
}

func (c *Client) Move(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return c.entries(ctx, MethodMove, entries, onEntry)
}

func (c *Client) Restore(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return c.entries(ctx, MethodRestore, entries, onEntry)
}

func (c *Client) Purge(ctx context.Context, entries []quarantine.Entry, onEntry func(int, quarantine.Entry) error) error {
	return c.entries(ctx, MethodPurge, entries, onEntry)
}

func (c *Client) entries(
	ctx context.Context,
	method string,
	entries []quarantine.Entry,
	onEntry func(int, quarantine.Entry) error,
) error {
	return c.call(ctx, method, entriesParams{Entries: entries}, func(frame Frame) error {
		if frame.Type != FrameEntry || frame.Entry == nil || onEntry == nil {
			return nil
		}
		return onEntry(frame.Index, *frame.Entry)
	}, nil)
}

func progressFrames(onProgress func(Progress)) func(Frame) error {
	if onProgress == nil {
		return nil
	}
	return func(frame Frame) error {
		if frame.Type == FrameProgress && frame.Progress != nil {
			onProgress(*frame.Progress)
		}
		return nil
	}
}

// call 发送一条请求并处理响应流，直到收到结果或错误帧。
func (c *Client) call(ctx context.Context, method string, params any, onFrame func(Frame) error, out any) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	closed := make(chan struct{})
	defer close(closed)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-closed:
		}
	}()

	request := Request{Method: method}
	if params != nil {
		raw, merr := json.Marshal(params)
		if merr != nil {
			return merr
		}
		request.Params = raw
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	decoder := json.NewDecoder(conn)
	for {
		var frame Frame
		if err := decoder.Decode(&frame); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}

		switch frame.Type {
		case FrameResult:
			if out == nil || len(frame.Result) == 0 {
				return nil
			}
			if err := json.Unmarshal(frame.Result, out); err != nil {
				return fmt.Errorf("特权执行结果解析失败: %w", err)
			}
			return nil
		case FrameError:
			return &RemoteError{Code: frame.Code, Message: frame.Message}
		default:
			if onFrame != nil {
				if err := onFrame(frame); err != nil {
					return err
				}
			}
		}
	}
}
