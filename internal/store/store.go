// Package store 是组件自己的 SQLite 库：采集到的原始数据、每一次运行的记录、发布文件的指纹。
//
// 组件靠这个库就能单独运行：不连平台数据库也能采集、比对、生成发布文件。
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema_*.sql
var schemas embed.FS

// Store 是一个打开的库。
type Store struct {
	db   *sql.DB
	path string
}

// Open 打开（必要时新建）path 上的库，并把表结构升到最新。
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 同一个进程里同一时间只留一个连接：SQLite 同一时间只允许一个写入者，
	// 排队交给驱动做，省去自己处理「库被锁」。
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, path: path}, nil
}

// Close 关闭库。
func (s *Store) Close() error { return s.db.Close() }

// Path 返回库文件的位置。
func (s *Store) Path() string { return s.path }

// DB 返回底层的连接池，给要用事务的调用方。
func (s *Store) DB() *sql.DB { return s.db }

// SchemaVersion 是这个程序认识的表结构的版本号：与库里的 PRAGMA user_version 是同一种写法，每加一个 schema_<版本>.sql 加一。
// 流水线用它给状态文件的缓存键带上版本号：表结构升了以后，旧版本的状态不再从缓存里取。
func SchemaVersion() int {
	names, err := schemaNames()
	if err != nil {
		return 0
	}
	return len(names)
}

// UserVersion 读一个库的表结构版本号（PRAGMA user_version）。
func UserVersion(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("读表结构的版本号: %w", err)
	}
	return version, nil
}

// Checkpoint 把 WAL 里的内容写进库文件，并把 WAL 截成空的。存状态以前调用：存下来的库文件是完整的，不带 WAL 文件。
// 有别的连接正占着库时（busy 不为 0）返回错误，这时不存。
func Checkpoint(db *sql.DB) error {
	var busy, logPages, checkpointed int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed); err != nil {
		return fmt.Errorf("把 WAL 写进库文件: %w", err)
	}
	if busy != 0 {
		return errors.New("把 WAL 写进库文件：库正被别的连接占着")
	}
	return nil
}

// Begin 开始一个事务。
func (s *Store) Begin() (*sql.Tx, error) { return s.db.Begin() }

// schemaNames 按版本号从小到大给出全部表结构文件的名字（文件名形如 schema_<版本>.sql）。
func schemaNames() ([]string, error) {
	entries, err := fs.ReadDir(schemas, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sortStrings(names)
	return names, nil
}

func migrate(db *sql.DB) error {
	names, err := schemaNames()
	if err != nil {
		return err
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf("库 %s 的表结构版本是 %d，比这个程序认识的 %d 新", "…", version, len(names))
	}
	for v := version; v < len(names); v++ {
		body, err := schemas.ReadFile(names[v])
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range splitStatements(string(body)) {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("建表（%s）: %w", names[v], err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func splitStatements(body string) []string {
	var out []string
	for _, part := range strings.Split(body, ";\n") {
		if strings.TrimSpace(part) != "" {
			out = append(out, part)
		}
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ErrNotFound 表示没有查到要找的行。
var ErrNotFound = errors.New("没有这一行")

// Exec 在事务里执行一条语句，出错时返回带语句开头的错误。
func Exec(tx *sql.Tx, sqlText string, args ...any) error {
	if _, err := tx.Exec(sqlText, args...); err != nil {
		return fmt.Errorf("%s: %w", firstWords(sqlText), err)
	}
	return nil
}

func firstWords(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// UTC 把时刻写成库里统一的写法：2026-12-21T01:37:05Z。
func UTC(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// ParseUTC 读回 UTC 写法的时刻。
func ParseUTC(s string) (time.Time, error) { return time.Parse("2006-01-02T15:04:05Z", s) }

// WithTx 在一个事务里运行 fn：fn 返回错误就回滚并把错误交回去。
func (s *Store) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
