package privsep

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/quarantine"
)

// Listen 创建特权 Socket，仅允许所有者和指定用户组访问。
func Listen(path, username string) (net.Listener, error) {
	if path == "" {
		return nil, errors.New("缺少 socket 路径")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		_ = listener.Close()
		return nil, err
	}
	if username == "" {
		return listener, nil
	}

	account, err := user.Lookup(username)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	gid, err := strconv.Atoi(account.Gid)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	// 只有 root 能修改归属，非 root 调试时保留当前所有者。
	if os.Geteuid() == 0 {
		if err := os.Chown(path, 0, gid); err != nil {
			_ = listener.Close()
			return nil, err
		}
	}
	return listener, nil
}

// LookupUID 解析用户名对应的 uid，空用户名返回 0 表示不做校验。
func LookupUID(username string) (int, error) {
	if username == "" {
		return 0, nil
	}
	account, err := user.Lookup(username)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(account.Uid)
}

// Server 把 Engine 暴露为 Unix Socket 服务。
type Server struct {
	Engine Engine
	// AllowedUID 非零时只接受该用户与 root 的连接。
	AllowedUID int
}

// Serve 处理连接直到 context 取消。
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close()
	if !s.authorized(conn) {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var req Request
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		return
	}

	// 先读完请求再监听对端关闭，避免与 JSON 解码器同时读取连接。
	// 解码器可能残留请求尾部字节，仅在读取出错时取消上下文。
	go func() {
		var probe [1]byte
		for {
			if _, err := conn.Read(probe[:]); err != nil {
				cancel()
				return
			}
		}
	}()

	s.dispatch(ctx, req, &frameWriter{enc: json.NewEncoder(conn)})
}

// authorized 校验对端 uid，socket 权限之外再收窄一层。
func (s *Server) authorized(conn net.Conn) bool {
	if s.AllowedUID <= 0 {
		return true
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return false
	}

	var cred *syscall.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || credErr != nil || cred == nil {
		return false
	}
	return cred.Uid == 0 || int(cred.Uid) == s.AllowedUID
}

func (s *Server) dispatch(ctx context.Context, req Request, w *frameWriter) {
	switch req.Method {
	case MethodSystem:
		info, err := s.Engine.System(ctx)
		w.result(info, err)

	case MethodInstalled:
		result, err := s.Engine.Installed(ctx)
		w.result(result, err)

	case MethodScan:
		var params scanParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		report, err := s.Engine.Scan(ctx, params.Whitelist, w.progress)
		w.result(report, err)

	case MethodJunkScan:
		report, err := s.Engine.JunkScan(ctx, w.progress)
		w.result(report, err)

	case MethodJunkDelete:
		var params junkDeleteParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.JunkDelete(ctx, params.Paths, params.DryRun)
		w.result(result, err)

	case MethodUsersDelete:
		var params usersDeleteParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.DeleteAppUsers(ctx, params.Usernames, params.Whitelist)
		w.result(result, err)

	case MethodDiskScan:
		var params diskScanParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		report, err := s.Engine.DiskScan(ctx, params.Root, w.progress)
		w.result(report, err)

	case MethodDiskWindow:
		var params diskWindowParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		node, err := s.Engine.DiskWindow(ctx, params.Path, params.Depth)
		w.result(node, err)

	case MethodDiskOverview:
		overview, err := s.Engine.DiskOverview(ctx)
		w.result(overview, err)

	case MethodDiskStatus:
		status, err := s.Engine.DiskStatus(ctx)
		w.result(status, err)

	case MethodDiskChildren:
		var query model.DiskChildrenQuery
		if !decodeParams(req.Params, &query, w) {
			return
		}
		page, err := s.Engine.DiskChildren(ctx, query)
		w.result(page, err)

	case MethodDiskTypes:
		var params diskTypesParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		report, err := s.Engine.DiskTypes(ctx, params.Path)
		w.result(report, err)

	case MethodDiskTypeFiles:
		var query model.DiskTypeFilesQuery
		if !decodeParams(req.Params, &query, w) {
			return
		}
		page, err := s.Engine.DiskTypeFiles(ctx, query)
		w.result(page, err)

	case MethodDiskCategories:
		result, err := s.Engine.DiskCategories(ctx)
		w.result(result, err)

	case MethodDiskSaveCategory:
		var payload model.DiskCategories
		if !decodeParams(req.Params, &payload, w) {
			return
		}
		result, err := s.Engine.DiskSaveCategories(ctx, payload.Categories)
		w.result(result, err)

	case MethodDiskClear:
		err := s.Engine.DiskClear(ctx)
		w.result(map[string]bool{"cleared": err == nil}, err)

	case MethodDiskMoveToTrash:
		var params diskMoveToTrashParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.DiskMoveToTrash(ctx, params.Path)
		w.result(result, err)

	case MethodTargetedScan:
		var query model.TargetedQuery
		if !decodeParams(req.Params, &query, w) {
			return
		}
		report, err := s.Engine.TargetedScan(ctx, query, w.progress)
		w.result(report, err)

	case MethodTargetedTrash:
		var params targetedTrashParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.TargetedMoveToTrash(ctx, params.Paths)
		w.result(result, err)

	case MethodTrashChildren:
		var params trashChildrenParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		entries, err := s.Engine.TrashChildren(ctx, params.Path)
		w.result(entries, err)

	case MethodTrashPaths:
		var params trashPathsParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.TrashPurgePaths(ctx, params.Paths, params.DryRun)
		w.result(result, err)

	case MethodTrashExpired:
		var params trashExpiredParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.TrashPurgeExpired(ctx, params.Days, params.DryRun, params.Now)
		w.result(result, err)

	case MethodDockerInspect:
		snapshot, err := s.Engine.DockerInspect(ctx)
		w.result(snapshot, err)

	case MethodDockerPrune:
		var params dockerPruneParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		result, err := s.Engine.DockerPrune(ctx, params.Containers, params.Images, params.DryRun)
		w.result(result, err)

	case MethodPlan:
		var params planParams
		if !decodeParams(req.Params, &params, w) {
			return
		}
		entries, problems, err := s.Engine.Plan(ctx, params.BatchID, params.Targets)
		w.result(planResult{Entries: entries, Problems: problems}, err)

	case MethodMove:
		s.runEntries(ctx, req, w, s.Engine.Move)

	case MethodRestore:
		s.runEntries(ctx, req, w, s.Engine.Restore)

	case MethodPurge:
		s.runEntries(ctx, req, w, s.Engine.Purge)

	default:
		w.fail(CodeInvalid, "未知方法: "+req.Method)
	}
}

// runEntries 执行批量文件操作，逐条回传结果以便调用方即时落盘。
func (s *Server) runEntries(
	ctx context.Context,
	req Request,
	w *frameWriter,
	run func(context.Context, []quarantine.Entry, func(int, quarantine.Entry) error) error,
) {
	var params entriesParams
	if !decodeParams(req.Params, &params, w) {
		return
	}
	err := run(ctx, params.Entries, func(index int, entry quarantine.Entry) error {
		w.entry(index, entry)
		return w.err
	})
	w.done(err)
}

func decodeParams(raw json.RawMessage, out any, w *frameWriter) bool {
	if len(raw) == 0 {
		return true
	}
	if err := json.Unmarshal(raw, out); err != nil {
		w.fail(CodeInvalid, "参数解析失败: "+err.Error())
		return false
	}
	return true
}

// frameWriter 顺序写出响应帧，首次写入失败后不再尝试。
type frameWriter struct {
	enc *json.Encoder
	err error
}

func (w *frameWriter) write(frame Frame) {
	if w.err != nil {
		return
	}
	w.err = w.enc.Encode(frame)
}

func (w *frameWriter) progress(p Progress) {
	w.write(Frame{Type: FrameProgress, Progress: &p})
}

func (w *frameWriter) entry(index int, entry quarantine.Entry) {
	w.write(Frame{Type: FrameEntry, Index: index, Entry: &entry})
}

func (w *frameWriter) done(err error) {
	if err != nil {
		w.fail(CodeInternal, err.Error())
		return
	}
	w.write(Frame{Type: FrameResult})
}

func (w *frameWriter) result(value any, err error) {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		w.fail(ErrorCode(err), err.Error())
		return
	}
	raw, merr := json.Marshal(value)
	if merr != nil {
		w.fail(CodeInternal, "结果编码失败: "+merr.Error())
		return
	}
	w.write(Frame{Type: FrameResult, Result: raw})
}

func (w *frameWriter) fail(code, message string) {
	w.write(Frame{Type: FrameError, Code: code, Message: message})
}
