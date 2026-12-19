package diskdb

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mrkinte/cleaner/internal/model"
)

func (d *DB) resolveDirScope(path string) (string, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return "", nil
	}
	clean = filepath.Clean(clean)
	row, ok, err := d.selfRow(clean)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("路径 %s 不在最近一次扫描结果中", clean)
	}
	if !row.IsDir {
		return "", fmt.Errorf("路径 %s 不是目录", clean)
	}
	return clean, nil
}

func subtreeBounds(root string) (string, string) {
	prefix := root
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix, prefix + "\xff"
}

// Types 统计指定目录范围内各类型文件的体积与数量。path 为空时统计全部存储空间。
func (d *DB) Types(path string) (model.DiskTypeReport, error) {
	clean, err := d.resolveDirScope(path)
	if err != nil {
		return model.DiskTypeReport{}, err
	}
	report := model.DiskTypeReport{Path: clean, Types: []model.DiskTypeStat{}}

	var rows *sql.Rows
	if clean == "" {
		rows, err = d.sql.Query(`
SELECT category, COALESCE(SUM(size_bytes), 0), COUNT(*)
FROM disk_nodes
WHERE is_dir = 0
GROUP BY category
ORDER BY SUM(size_bytes) DESC, category ASC`)
	} else {
		low, high := subtreeBounds(clean)
		rows, err = d.sql.Query(`
SELECT category, COALESCE(SUM(size_bytes), 0), COUNT(*)
FROM disk_nodes
WHERE is_dir = 0 AND path >= ? AND path < ?
GROUP BY category
ORDER BY SUM(size_bytes) DESC, category ASC`, low, high)
	}
	if err != nil {
		return report, err
	}
	defer rows.Close()

	for rows.Next() {
		var stat model.DiskTypeStat
		if err := rows.Scan(&stat.Category, &stat.SizeBytes, &stat.Count); err != nil {
			return report, err
		}
		report.TotalBytes += stat.SizeBytes
		report.TotalCount += stat.Count
		report.Types = append(report.Types, stat)
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	return report, nil
}

// TypeFiles 分页查询指定目录范围内某类型的文件，按体积降序排列。
func (d *DB) TypeFiles(q model.DiskTypeFilesQuery) (model.DiskTypeFilesPage, error) {
	page := model.DiskTypeFilesPage{Items: []model.DiskNode{}}
	clean, err := d.resolveDirScope(q.Path)
	if err != nil {
		return page, err
	}
	category := strings.TrimSpace(q.Category)
	if category == "" {
		return page, fmt.Errorf("缺少文件类型")
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	var total int
	if clean == "" {
		err = d.sql.QueryRow(
			`SELECT COUNT(*) FROM disk_nodes WHERE is_dir = 0 AND category = ?`,
			category,
		).Scan(&total)
	} else {
		low, high := subtreeBounds(clean)
		err = d.sql.QueryRow(
			`SELECT COUNT(*) FROM disk_nodes WHERE is_dir = 0 AND category = ? AND path >= ? AND path < ?`,
			category, low, high,
		).Scan(&total)
	}
	if err != nil {
		return page, err
	}
	page.Total = total
	if total == 0 || offset >= total {
		return page, nil
	}

	var rows *sql.Rows
	if clean == "" {
		rows, err = d.sql.Query(
			`SELECT `+nodeColumns+` FROM disk_nodes WHERE is_dir = 0 AND category = ? ORDER BY size_bytes DESC, path ASC LIMIT ? OFFSET ?`,
			category, limit, offset,
		)
	} else {
		low, high := subtreeBounds(clean)
		rows, err = d.sql.Query(
			`SELECT `+nodeColumns+` FROM disk_nodes WHERE is_dir = 0 AND category = ? AND path >= ? AND path < ? ORDER BY size_bytes DESC, path ASC LIMIT ? OFFSET ?`,
			category, low, high, limit, offset,
		)
	}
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
