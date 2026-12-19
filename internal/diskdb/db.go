// Package diskdb 使用 SQLite 持久化空间分析结果。
package diskdb

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

// DB 是空间分析结果的持久化存储。
type DB struct {
	path    string
	sql     *sql.DB
	writeMu sync.Mutex
}

// Open 打开或创建分析数据库。文件损坏时备份后重建。
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	db, err := open(path)
	if err != nil && isCorrupt(err) {
		if berr := backupCorrupt(path); berr != nil {
			return nil, berr
		}
		db, err = open(path)
	}
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return db, nil
}

func open(path string) (*DB, error) {
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	raw.SetMaxOpenConns(4)
	raw.SetMaxIdleConns(4)

	db := &DB{path: path, sql: raw}
	if err := raw.Ping(); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if err := db.init(); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return db, nil
}

func (d *DB) init() error {
	var mode string
	if err := d.sql.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	var version int
	if err := d.sql.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 0 && version != schemaVersion {
		// 开发阶段不做旧版本兼容，直接重建分析库。
		if _, err := d.sql.Exec(`DROP TABLE IF EXISTS disk_nodes; DROP TABLE IF EXISTS disk_snapshots; DROP TABLE IF EXISTS file_categories`); err != nil {
			return err
		}
		version = 0
	}
	if version == 0 {
		return d.createSchema()
	}
	return nil
}

func (d *DB) createSchema() error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(schemaSQL); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := seedCategories(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

// Close 关闭数据库。
func (d *DB) Close() error {
	return d.sql.Close()
}

func (d *DB) fileSize() int64 {
	var total int64
	for _, p := range []string{d.path, d.path + "-wal", d.path + "-shm"} {
		if info, err := os.Stat(p); err == nil {
			total += info.Size()
		}
	}
	return total
}

func isCorrupt(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, key := range []string{"malformed", "not a database", "file is encrypted", "database disk image"} {
		if strings.Contains(msg, key) {
			return true
		}
	}
	return false
}

func backupCorrupt(path string) error {
	suffix := ".corrupt-" + time.Now().Format("20060102-150405")
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if err := os.Rename(p, p+suffix); err != nil {
			return err
		}
	}
	return nil
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS disk_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    root TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    started_at INTEGER NOT NULL,
    finished_at INTEGER NOT NULL DEFAULT 0,
    total_bytes INTEGER NOT NULL DEFAULT 0,
    total_count INTEGER NOT NULL DEFAULT 0,
    warnings TEXT NOT NULL DEFAULT '[]',
    message TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS disk_nodes (
    path TEXT PRIMARY KEY,
    parent_path TEXT NOT NULL,
    name TEXT NOT NULL,
    is_dir INTEGER NOT NULL,
    size_bytes INTEGER NOT NULL,
    item_count INTEGER NOT NULL,
    mod_time INTEGER NOT NULL,
    ctime INTEGER NOT NULL,
    category TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_disk_nodes_parent ON disk_nodes(parent_path);
CREATE INDEX IF NOT EXISTS idx_disk_nodes_category ON disk_nodes(category, path);

CREATE TABLE IF NOT EXISTS file_categories (
    key TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    exts TEXT NOT NULL DEFAULT '[]',
    color TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
`
