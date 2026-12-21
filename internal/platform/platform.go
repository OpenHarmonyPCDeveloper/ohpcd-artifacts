// Package platform 连接平台的数据库：比对时读约定的 9 张表（第 10 节），切换以后写这 9 张表。
//
// 这 9 张表是组件与平台之间的约定（设计第 5.1 节）：列、唯一键、删除规则以平台为准。
// 连接串从环境变量 OHPCD_DB_URL 来，不写进命令的参数，也不输出。
package platform

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // 驱动名 pgx
)

// Table 是约定的一张表：比对与更新时用它。
type Table struct {
	Name   string   // 平台的表名
	Mirror string   // 组件库里映像的表名；空表示没有映像（python_wheels 由 registry_files 得出）
	Keys   []string // 一行的键：比对按它配对，更新按它找已有的行
}

// Tables 是约定的 9 张表，顺序与设计第 5.1 节相同。
var Tables = []Table{
	{Name: "python_support", Mirror: "py_support", Keys: []string{"name"}},
	{Name: "python_support_daily", Mirror: "py_support_daily", Keys: []string{"date"}},
	{Name: "npm_packages", Mirror: "npm_packages", Keys: []string{"name"}},
	{Name: "npm_daily", Mirror: "npm_daily", Keys: []string{"date"}},
	{Name: "support_sync_state", Mirror: "support_sync_state", Keys: []string{"key"}},
	{Name: "hot_packages_stats", Mirror: "hot_packages_stats", Keys: []string{"repo"}},
	{Name: "python_packages", Mirror: "py_packages", Keys: []string{"name", "version"}},
	{Name: "reg_packages", Mirror: "reg_packages", Keys: []string{"name", "version"}},
	{Name: "python_wheels", Mirror: "", Keys: []string{"filename"}},
}

// IgnoredColumns 是比对时不比的列：两边写入的时刻不同，内容一样时值也不同（设计第 5.1 节）。
var IgnoredColumns = []string{"first_seen", "last_seen", "uploaded_at", "synced_at", "updated_at",
	"generated_at", "stats_date", "created_at"}

// JSONColumns 是内容是 JSON 的列：比较时按内容比，不按文字的写法比。
var JSONColumns = []string{"payload", "requires_dist", "deps"}

// Open 连接平台的数据库。dsn 是环境变量 OHPCD_DB_URL 的值；平台后端用的是 SQLAlchemy 的写法
// （如 postgresql+psycopg://…），这里换成驱动认的写法。
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("没有设置 OHPCD_DB_URL，连接不了平台的数据库")
	}
	db, err := sql.Open("pgx", NormalizeDSN(dsn))
	if err != nil {
		return nil, err
	}
	// 比对与写入都是串行的，不需要多个连接。
	db.SetMaxOpenConns(2)
	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接平台的数据库失败: %w", err)
	}
	return db, nil
}

// NormalizeDSN 把连接串换成 pgx 认的写法：postgresql+psycopg://、postgresql+asyncpg:// 这类
// 带驱动名的地址去掉「+驱动名」；postgres:// 也认；key=value 的写法原样交回去。
func NormalizeDSN(dsn string) string {
	s := strings.TrimSpace(dsn)
	for _, prefix := range []string{"postgresql", "postgres"} {
		if strings.HasPrefix(s, prefix+"+") {
			if i := strings.Index(s, "://"); i > 0 {
				return "postgres" + s[i:]
			}
		}
	}
	return s
}

// Quote 给表名或列名加上平台的引号。
func Quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// Columns 返回平台上一张表实际有的列，按定义的顺序。
func Columns(ctx context.Context, q Queryer, table string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT column_name FROM information_schema.columns
	    WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// Queryer 是能执行查询的最小接口：*sql.DB、*sql.Tx 与 *sql.Conn 都满足。
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ReadContext 在只读的事务里运行 fn：比对只读平台的表，不留下任何改动。
func ReadContext(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}
