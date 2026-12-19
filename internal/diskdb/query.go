package diskdb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mrkinte/cleaner/internal/fnos"
	"github.com/mrkinte/cleaner/internal/model"
)

func fromUnixNano(ns int64) time.Time {
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

func rowToNode(row nodeRow) model.DiskNode {
	return model.DiskNode{
		Name:      row.Name,
		Path:      row.Path,
		SizeBytes: row.SizeBytes,
		ItemCount: row.ItemCount,
		ModTime:   fromUnixNano(row.ModTime),
		IsDir:     row.IsDir,
	}
}

func (d *DB) selfRow(path string) (nodeRow, bool, error) {
	row, err := scanNodeRow(d.sql.QueryRow(`SELECT `+nodeColumns+` FROM disk_nodes WHERE path = ?`, path))
	if errors.Is(err, sql.ErrNoRows) {
		return nodeRow{}, false, nil
	}
	if err != nil {
		return nodeRow{}, false, err
	}
	return row, true, nil
}

func (d *DB) rootPaths() ([]string, error) {
	rows, err := d.sql.Query(`SELECT path FROM disk_nodes WHERE parent_path = '' ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) latestSnapshot() (model.DiskSnapshot, bool, error) {
	var snap model.DiskSnapshot
	var started, finished int64
	var warnings string
	err := d.sql.QueryRow(
		`SELECT id, root, status, started_at, finished_at, total_bytes, total_count, warnings, message
FROM disk_snapshots WHERE status = 'completed' ORDER BY id DESC LIMIT 1`,
	).Scan(&snap.ID, &snap.Root, &snap.Status, &started, &finished, &snap.TotalBytes, &snap.TotalCount, &warnings, &snap.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return snap, false, nil
	}
	if err != nil {
		return snap, false, err
	}
	snap.StartedAt = fromUnixNano(started)
	snap.FinishedAt = fromUnixNano(finished)
	if warnings != "" {
		_ = json.Unmarshal([]byte(warnings), &snap.Warnings)
	}
	return snap, true, nil
}

// Status 返回最近一次完成扫描的简要状态。
func (d *DB) Status() (model.DiskStatus, error) {
	status := model.DiskStatus{DBSizeBytes: d.fileSize()}
	snap, ok, err := d.latestSnapshot()
	if err != nil {
		return status, err
	}
	if ok {
		status.Scanned = true
		status.Snapshot = &snap
	}
	return status, nil
}

// Overview 返回最近一次完成扫描的概览与根节点窗口。
func (d *DB) Overview(depth int) (model.DiskOverview, error) {
	if depth <= 0 {
		depth = fnos.DiskWindowDepth
	}
	overview := model.DiskOverview{DBSizeBytes: d.fileSize()}
	snap, ok, err := d.latestSnapshot()
	if err != nil {
		return overview, err
	}
	if !ok {
		return overview, nil
	}
	overview.Scanned = true
	overview.Snapshot = &snap

	paths, err := d.rootPaths()
	if err != nil {
		return overview, err
	}
	roots := make([]model.DiskNode, 0, len(paths))
	for _, p := range paths {
		node, werr := d.Window(p, depth)
		if werr != nil {
			return overview, werr
		}
		roots = append(roots, node)
	}
	warnings := snap.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	overview.Report = &model.DiskReport{
		ID:         strconv.FormatInt(snap.ID, 10),
		StartedAt:  snap.StartedAt,
		FinishedAt: snap.FinishedAt,
		Roots:      roots,
		TotalBytes: snap.TotalBytes,
		TotalCount: snap.TotalCount,
		Warnings:   warnings,
	}
	return overview, nil
}

// Window 返回节点及向下 depth 层的窗口。
// 节点在整圆中的绝对角度与大小成正比，绝对角度小于 DiskMinSectorAngle 的子项不进入窗口且不展开。
func (d *DB) Window(path string, depth int) (model.DiskNode, error) {
	if depth <= 0 {
		depth = fnos.DiskWindowDepth
	}
	row, ok, err := d.selfRow(path)
	if err != nil {
		return model.DiskNode{}, err
	}
	if !ok {
		return model.DiskNode{}, fmt.Errorf("路径 %s 不在最近一次扫描结果中", path)
	}
	root := rowToNode(row)
	if !root.IsDir || root.SizeBytes <= 0 {
		return root, nil
	}

	threshold := float64(root.SizeBytes) * fnos.DiskMinSectorAngle / (2 * math.Pi)
	nodeIndex := map[string]*model.DiskNode{path: &root}
	parents := []string{path}
	for level := 0; level < depth && len(parents) > 0; level++ {
		children, qerr := d.childrenAbove(parents, threshold)
		if qerr != nil {
			return model.DiskNode{}, qerr
		}
		next := make([]string, 0)
		for _, parent := range parents {
			parentNode := nodeIndex[parent]
			list := children[parent]
			if len(list) == 0 {
				continue
			}
			parentNode.Children = list
			for i := range parentNode.Children {
				child := &parentNode.Children[i]
				nodeIndex[child.Path] = child
				if child.IsDir {
					next = append(next, child.Path)
				}
			}
		}
		parents = next
	}
	return root, nil
}

func (d *DB) childrenAbove(parents []string, threshold float64) (map[string][]model.DiskNode, error) {
	children := make(map[string][]model.DiskNode)
	const chunk = 400

	for start := 0; start < len(parents); start += chunk {
		end := start + chunk
		if end > len(parents) {
			end = len(parents)
		}
		batch := parents[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		query := `SELECT ` + nodeColumns + ` FROM disk_nodes
WHERE parent_path IN (` + placeholders + `) AND size_bytes >= ?
ORDER BY parent_path, size_bytes DESC, name ASC`
		args := make([]any, 0, len(batch)+1)
		for _, p := range batch {
			args = append(args, p)
		}
		args = append(args, threshold)

		rows, err := d.sql.Query(query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			row, serr := scanNodeRow(rows)
			if serr != nil {
				rows.Close()
				return nil, serr
			}
			children[row.ParentPath] = append(children[row.ParentPath], rowToNode(row))
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return children, nil
}

func sortClause(sortKey string, desc bool) (string, string) {
	var col string
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "name":
		col = "name"
	case "items":
		col = "item_count"
	case "time":
		col = "mod_time"
	default:
		col = "size_bytes"
	}
	if desc {
		return col, "DESC"
	}
	return col, "ASC"
}

func (d *DB) virtualParent() (model.DiskNode, error) {
	var size int64
	var count int
	if err := d.sql.QueryRow(
		`SELECT COALESCE(SUM(size_bytes), 0), COALESCE(SUM(item_count), 0) FROM disk_nodes WHERE parent_path = ''`,
	).Scan(&size, &count); err != nil {
		return model.DiskNode{}, err
	}
	node := model.DiskNode{Name: "存储空间", Path: "", SizeBytes: size, ItemCount: count, IsDir: true}
	var finished int64
	if err := d.sql.QueryRow(`SELECT finished_at FROM disk_snapshots WHERE status = 'completed' ORDER BY id DESC LIMIT 1`).Scan(&finished); err == nil {
		node.ModTime = fromUnixNano(finished)
	}
	return node, nil
}

// Children 分页查询目录的直接子项，按指定字段排序。
func (d *DB) Children(q model.DiskChildrenQuery) (model.DiskChildrenPage, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	page := model.DiskChildrenPage{Items: []model.DiskNode{}}
	var err error
	if q.Path == "" {
		page.Parent, err = d.virtualParent()
		if err != nil {
			return page, err
		}
	} else {
		row, ok, serr := d.selfRow(q.Path)
		if serr != nil {
			return page, serr
		}
		if !ok {
			return page, fmt.Errorf("路径 %s 不在最近一次扫描结果中", q.Path)
		}
		page.Parent = rowToNode(row)
	}

	var total int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM disk_nodes WHERE parent_path = ?`, q.Path).Scan(&total); err != nil {
		return page, err
	}
	page.Total = total
	if total == 0 || offset >= total {
		return page, nil
	}

	orderCol, dir := sortClause(q.Sort, q.Desc)
	query := `SELECT ` + nodeColumns + ` FROM disk_nodes WHERE parent_path = ? ORDER BY ` + orderCol + ` ` + dir + `, path ASC LIMIT ? OFFSET ?`
	rows, err := d.sql.Query(query, q.Path, limit, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		row, serr := scanNodeRow(rows)
		if serr != nil {
			return page, serr
		}
		page.Items = append(page.Items, rowToNode(row))
	}
	return page, rows.Err()
}

// Clear 清空分析数据与扫描记录，保留文件类型分类规则。
func (d *DB) Clear() error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM disk_nodes`); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM disk_snapshots`); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = d.sql.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	if _, err := d.sql.Exec(`VACUUM`); err != nil {
		return err
	}
	return nil
}
