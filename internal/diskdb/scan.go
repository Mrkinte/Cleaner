package diskdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

const snapshotKeep = 50

const nodeColumns = "path, parent_path, name, is_dir, size_bytes, item_count, mod_time, ctime, category"

const upsertNodeSQL = `
INSERT INTO disk_nodes (path, parent_path, name, is_dir, size_bytes, item_count, mod_time, ctime, category)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(path) DO UPDATE SET
    parent_path = excluded.parent_path,
    name = excluded.name,
    is_dir = excluded.is_dir,
    size_bytes = excluded.size_bytes,
    item_count = excluded.item_count,
    mod_time = excluded.mod_time,
    ctime = excluded.ctime,
    category = excluded.category`

const deleteSubtreeSQL = `
DELETE FROM disk_nodes
WHERE path = ?1 OR (path >= ?2 AND path < ?3)`

type nodeRow struct {
	Path       string
	ParentPath string
	Name       string
	IsDir      bool
	SizeBytes  int64
	ItemCount  int
	ModTime    int64
	CTime      int64
	Category   string
}

func scanNodeRow(scanner interface{ Scan(...any) error }) (nodeRow, error) {
	var row nodeRow
	var isDir int
	err := scanner.Scan(&row.Path, &row.ParentPath, &row.Name, &isDir, &row.SizeBytes, &row.ItemCount, &row.ModTime, &row.CTime, &row.Category)
	row.IsDir = isDir != 0
	return row, err
}

func sameNode(a, b nodeRow) bool {
	return a.ParentPath == b.ParentPath &&
		a.Name == b.Name &&
		a.IsDir == b.IsDir &&
		a.SizeBytes == b.SizeBytes &&
		a.ItemCount == b.ItemCount &&
		a.ModTime == b.ModTime &&
		a.CTime == b.CTime &&
		a.Category == b.Category
}

// Scan 遍历目录树并把结果写入数据库。已有节点元数据未变化时跳过写入。
// root 为空时全量扫描全部存储空间并清理不存在的顶层根，否则只刷新该子树并重算祖先聚合。
func (d *DB) Scan(ctx context.Context, disk fnos.Disk, root string, progress func(percent int, message string)) (*model.DiskReport, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if progress == nil {
		progress = func(int, string) {}
	}
	cleanRoot := strings.TrimSpace(root)
	if cleanRoot != "" {
		cleanRoot = filepath.Clean(cleanRoot)
	}
	full := cleanRoot == ""
	if _, err := disk.ResolveRoots(cleanRoot); err != nil {
		return nil, err
	}

	categories, err := d.Categories()
	if err != nil {
		return nil, err
	}
	classifier := newFileClassifier(categories.Categories)

	started := time.Now()
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}

	sink, err := newScanSink(tx, classifier)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}

	walkRes, walkErr := disk.Walk(ctx, cleanRoot, progress, sink)
	if walkErr == nil {
		walkErr = d.afterWalk(tx, walkRes, full)
	}
	if walkErr != nil {
		_ = sink.Close()
		_ = tx.Rollback()
		status := "failed"
		if errors.Is(walkErr, context.Canceled) || errors.Is(walkErr, context.DeadlineExceeded) {
			status = "canceled"
		}
		d.recordSnapshot(cleanRoot, status, started, time.Now(), walkRes.Warnings, walkErr.Error())
		return nil, walkErr
	}

	totalBytes, totalCount, err := rootTotals(tx)
	if err != nil {
		_ = sink.Close()
		_ = tx.Rollback()
		d.recordSnapshot(cleanRoot, "failed", started, time.Now(), walkRes.Warnings, err.Error())
		return nil, err
	}
	finished := time.Now()
	snapID, err := insertSnapshot(tx, cleanRoot, "completed", started, finished, totalBytes, totalCount, walkRes.Warnings)
	if err != nil {
		_ = sink.Close()
		_ = tx.Rollback()
		d.recordSnapshot(cleanRoot, "failed", started, finished, walkRes.Warnings, err.Error())
		return nil, err
	}
	if err := sink.Close(); err != nil {
		_ = tx.Rollback()
		d.recordSnapshot(cleanRoot, "failed", started, finished, walkRes.Warnings, err.Error())
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		d.recordSnapshot(cleanRoot, "failed", started, finished, walkRes.Warnings, err.Error())
		return nil, err
	}
	_, _ = d.sql.Exec(`DELETE FROM disk_snapshots WHERE id NOT IN (SELECT id FROM disk_snapshots ORDER BY id DESC LIMIT ?)`, snapshotKeep)

	var rootPaths []string
	if full {
		rootPaths, err = d.rootPaths()
		if err != nil {
			return nil, err
		}
	} else {
		rootPaths = make([]string, 0, len(walkRes.Roots))
		for _, r := range walkRes.Roots {
			rootPaths = append(rootPaths, r.Path)
		}
	}

	rep := &model.DiskReport{
		ID:         strconv.FormatInt(snapID, 10),
		StartedAt:  started,
		FinishedAt: finished,
		Roots:      make([]model.DiskNode, 0, len(rootPaths)),
		TotalBytes: totalBytes,
		TotalCount: totalCount,
		Warnings:   walkRes.Warnings,
	}
	if rep.Warnings == nil {
		rep.Warnings = []string{}
	}
	for _, p := range rootPaths {
		node, werr := d.Window(p, fnos.DiskWindowDepth)
		if werr != nil {
			return nil, werr
		}
		rep.Roots = append(rep.Roots, node)
	}
	return rep, nil
}

// afterWalk 处理顶层根清理或子目录扫描后的祖先聚合重算。
func (d *DB) afterWalk(tx *sql.Tx, walkRes fnos.WalkResult, full bool) error {
	if full {
		scanned := make(map[string]struct{}, len(walkRes.Roots))
		for _, r := range walkRes.Roots {
			scanned[r.Path] = struct{}{}
		}
		rows, err := tx.Query(`SELECT path FROM disk_nodes WHERE parent_path = ''`)
		if err != nil {
			return err
		}
		var stale []string
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return err
			}
			if _, ok := scanned[p]; !ok {
				stale = append(stale, p)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, p := range stale {
			if _, err := tx.Exec(deleteSubtreeSQL, p, p+"/", p+"0"); err != nil {
				return err
			}
		}
		return nil
	}

	for _, root := range walkRes.Roots {
		var parent string
		err := tx.QueryRow(`SELECT parent_path FROM disk_nodes WHERE path = ?`, root.Path).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		for parent != "" {
			row, ok, err := selfRowTx(tx, parent)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			var size int64
			var count int
			err = tx.QueryRow(
				`SELECT COALESCE(SUM(size_bytes), 0), COALESCE(SUM(1 + item_count), 0) FROM disk_nodes WHERE parent_path = ?`,
				parent,
			).Scan(&size, &count)
			if err != nil {
				return err
			}
			next := row.ParentPath
			row.SizeBytes = size
			row.ItemCount = count
			if info, serr := os.Lstat(parent); serr == nil {
				row.ModTime = info.ModTime().UnixNano()
				row.CTime = ctimeNano(info)
			}
			if err := upsertRowTx(tx, row); err != nil {
				return err
			}
			parent = next
		}
	}
	return nil
}

func rootTotals(tx *sql.Tx) (int64, int, error) {
	var bytes int64
	var count int
	err := tx.QueryRow(
		`SELECT COALESCE(SUM(size_bytes), 0), COALESCE(SUM(item_count), 0) FROM disk_nodes WHERE parent_path = ''`,
	).Scan(&bytes, &count)
	return bytes, count, err
}

func insertSnapshot(tx *sql.Tx, root, status string, started, finished time.Time, totalBytes int64, totalCount int, warnings []string) (int64, error) {
	raw, err := json.Marshal(warnings)
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(
		`INSERT INTO disk_snapshots (root, status, started_at, finished_at, total_bytes, total_count, warnings, message)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		root, status, started.UnixNano(), finished.UnixNano(), totalBytes, totalCount, string(raw), "",
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *DB) recordSnapshot(root, status string, started, finished time.Time, warnings []string, message string) {
	if warnings == nil {
		warnings = []string{}
	}
	raw, err := json.Marshal(warnings)
	if err != nil {
		return
	}
	_, _ = d.sql.Exec(
		`INSERT INTO disk_snapshots (root, status, started_at, finished_at, total_bytes, total_count, warnings, message)
VALUES (?, ?, ?, ?, 0, 0, ?, ?)`,
		root, status, started.UnixNano(), finished.UnixNano(), string(raw), message,
	)
}

type dirFrame struct {
	path         string
	parent       string
	selfExisting *nodeRow
	existing     map[string]nodeRow
	seen         map[string]struct{}
}

type scanSink struct {
	tx             *sql.Tx
	classifier     *fileClassifier
	upsert         *sql.Stmt
	deleteSubtree  *sql.Stmt
	selectSelf     *sql.Stmt
	selectChildren *sql.Stmt
	frames         []*dirFrame
}

func newScanSink(tx *sql.Tx, classifier *fileClassifier) (*scanSink, error) {
	s := &scanSink{tx: tx, classifier: classifier}
	var err error
	if s.upsert, err = tx.Prepare(upsertNodeSQL); err != nil {
		return nil, err
	}
	if s.deleteSubtree, err = tx.Prepare(deleteSubtreeSQL); err != nil {
		_ = s.Close()
		return nil, err
	}
	if s.selectSelf, err = tx.Prepare(`SELECT ` + nodeColumns + ` FROM disk_nodes WHERE path = ?`); err != nil {
		_ = s.Close()
		return nil, err
	}
	if s.selectChildren, err = tx.Prepare(`SELECT ` + nodeColumns + ` FROM disk_nodes WHERE parent_path = ?`); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *scanSink) Close() error {
	var first error
	for _, stmt := range []*sql.Stmt{s.upsert, s.deleteSubtree, s.selectSelf, s.selectChildren} {
		if stmt == nil {
			continue
		}
		if err := stmt.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *scanSink) top() *dirFrame {
	if len(s.frames) == 0 {
		return nil
	}
	return s.frames[len(s.frames)-1]
}

func (s *scanSink) selfRow(path string) (*nodeRow, bool, error) {
	row, err := scanNodeRow(s.selectSelf.QueryRow(path))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

func (s *scanSink) childrenRows(parent string) (map[string]nodeRow, error) {
	rows, err := s.selectChildren.Query(parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]nodeRow)
	for rows.Next() {
		row, serr := scanNodeRow(rows)
		if serr != nil {
			return nil, serr
		}
		out[row.Name] = row
	}
	return out, rows.Err()
}

func (s *scanSink) BeginDir(dir fnos.DiskEntry) error {
	parent := dir.ParentPath
	if parent == "" {
		candidate := filepath.Dir(dir.Path)
		if candidate != dir.Path && candidate != string(os.PathSeparator) {
			if _, ok, err := s.selfRow(candidate); err != nil {
				return err
			} else if ok {
				parent = candidate
			}
		}
	}

	self, _, err := s.selfRow(dir.Path)
	if err != nil {
		return err
	}
	existing, err := s.childrenRows(dir.Path)
	if err != nil {
		return err
	}
	s.frames = append(s.frames, &dirFrame{
		path:         dir.Path,
		parent:       parent,
		selfExisting: self,
		existing:     existing,
		seen:         make(map[string]struct{}, len(existing)),
	})
	return nil
}

func (s *scanSink) VisitFile(file fnos.DiskEntry) error {
	frame := s.top()
	if frame == nil {
		return fmt.Errorf("遍历状态异常: 缺少父目录 %s", file.ParentPath)
	}
	frame.seen[file.Name] = struct{}{}

	row := nodeRow{
		Path:       file.Path,
		ParentPath: frame.path,
		Name:       file.Name,
		IsDir:      false,
		SizeBytes:  file.SizeBytes,
		ItemCount:  0,
		ModTime:    file.ModTime.UnixNano(),
		CTime:      file.CTime.UnixNano(),
		Category:   s.classifier.classify(file.Name),
	}
	existing, ok := frame.existing[file.Name]
	if ok && !existing.IsDir && sameNode(existing, row) {
		return nil
	}
	if ok && existing.IsDir {
		if _, err := s.deleteSubtree.Exec(file.Path, file.Path+"/", file.Path+"0"); err != nil {
			return err
		}
	}
	_, err := s.upsert.Exec(row.Path, row.ParentPath, row.Name, boolInt(row.IsDir), row.SizeBytes, row.ItemCount, row.ModTime, row.CTime, row.Category)
	return err
}

func (s *scanSink) EndDir(dir fnos.DiskEntry) error {
	frame := s.top()
	if frame == nil || frame.path != dir.Path {
		return fmt.Errorf("遍历状态异常: 结束目录 %s", dir.Path)
	}
	s.frames = s.frames[:len(s.frames)-1]

	for name, row := range frame.existing {
		if _, seen := frame.seen[name]; seen {
			continue
		}
		if _, err := s.deleteSubtree.Exec(row.Path, row.Path+"/", row.Path+"0"); err != nil {
			return err
		}
	}

	row := nodeRow{
		Path:       dir.Path,
		ParentPath: frame.parent,
		Name:       dir.Name,
		IsDir:      true,
		SizeBytes:  dir.SizeBytes,
		ItemCount:  dir.ItemCount,
		ModTime:    dir.ModTime.UnixNano(),
		CTime:      dir.CTime.UnixNano(),
	}
	if frame.selfExisting == nil || !sameNode(*frame.selfExisting, row) {
		if _, err := s.upsert.Exec(row.Path, row.ParentPath, row.Name, boolInt(row.IsDir), row.SizeBytes, row.ItemCount, row.ModTime, row.CTime, row.Category); err != nil {
			return err
		}
	}

	if len(s.frames) > 0 {
		s.frames[len(s.frames)-1].seen[dir.Name] = struct{}{}
	}
	return nil
}

func selfRowTx(tx *sql.Tx, path string) (nodeRow, bool, error) {
	row, err := scanNodeRow(tx.QueryRow(`SELECT `+nodeColumns+` FROM disk_nodes WHERE path = ?`, path))
	if errors.Is(err, sql.ErrNoRows) {
		return nodeRow{}, false, nil
	}
	if err != nil {
		return nodeRow{}, false, err
	}
	return row, true, nil
}

func upsertRowTx(tx *sql.Tx, row nodeRow) error {
	_, err := tx.Exec(upsertNodeSQL, row.Path, row.ParentPath, row.Name, boolInt(row.IsDir), row.SizeBytes, row.ItemCount, row.ModTime, row.CTime, row.Category)
	return err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func ctimeNano(info os.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec).UnixNano()
	}
	return info.ModTime().UnixNano()
}
