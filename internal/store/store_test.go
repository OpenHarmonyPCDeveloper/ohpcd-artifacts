package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenTwiceAndRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "artifacts.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 再打开一次：表结构已经是最新，不应当再动。
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatalf("第二次打开：%v", err)
	}
	defer s.Close()
	var version int
	if err := s.DB().QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 3 {
		t.Fatalf("表结构版本：%v，%d", err, version)
	}

	id := NewRunID("registry", ParseUTCOrDie("2026-12-21T01:37:05Z"))
	if id[:16] != "20261221T013705Z" || id[17:25] != "registry" || len(id) != 30 {
		t.Errorf("运行编号的写法不对：%s", id)
	}

	// 一件事运行两次（第一次失败、第二次成功），最近的一次是第二次。
	first, _ := s.StartRun("registry", map[string]string{"a": "1"})
	if err := s.Finish(first, map[string]string{"out": "x"}, map[string]any{"ok": false}, nil, "boom"); err != nil {
		t.Fatal(err)
	}
	second, _ := s.StartRun("registry", nil)
	if err := s.Finish(second, nil, map[string]any{"ok": true}, map[string]int{"n": 2}, ""); err != nil {
		t.Fatal(err)
	}

	rec, err := s.GetRun(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != StatusFailed || rec.Error != "boom" || rec.Inputs["a"] != "1" || rec.Outputs["out"] != "x" {
		t.Errorf("失败的运行记录不对：%+v", rec)
	}
	if string(rec.Result) != `{"ok":false}` || rec.Details != nil {
		t.Errorf("结果与细节不对：%s %s", rec.Result, rec.Details)
	}
	last, err := s.LastRun("registry")
	if err != nil || last.ID != second.ID {
		t.Fatalf("最近的一次运行：%v %+v", err, last)
	}
	if last.Status != StatusOK || last.Error != "" || string(last.Details) != `{"n":2}` {
		t.Errorf("成功的运行记录不对：%+v", last)
	}
	if _, err := s.GetRun("nope"); err != ErrNotFound {
		t.Errorf("取不存在的运行应当报没有这一行，得到 %v", err)
	}
}

func TestForeignKeyCascade(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.DB().Exec(`INSERT INTO registry_packages (registry, name, first_seen, last_seen) VALUES ('pypi', 'a', 'x', 'x')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB().Exec(`INSERT INTO registry_versions (package_id, name, first_seen, last_seen) VALUES (1, '1.0', 'x', 'x')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`DELETE FROM registry_packages WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = s.DB().QueryRow(`SELECT COUNT(*) FROM registry_versions`).Scan(&n)
	if n != 0 {
		t.Errorf("包删掉以后它的版本标签应当跟着删掉，还剩 %d 行", n)
	}
}

// 按第 2 版的表结构建一个库（旧的程序留下的），写几行，再用现在的程序打开：表结构升到第 3 版，
// 版本标签多出 sizes_push_at 一列（都是空），原来的行都在。
func TestMigrateFromVersion2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"schema_1.sql", "schema_2.sql"} {
		body, err := schemas.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range splitStatements(string(body)) {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("按第 2 版建表（%s）：%v", name, err)
			}
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO registry_packages (registry, name, first_seen, last_seen) VALUES ('pypi', 'numpy', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO registry_versions (package_id, name, push_at, first_seen, last_seen) VALUES (1, '2.2.6', '2026-11-01T00:00:00Z', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("打开第 2 版的库：%v", err)
	}
	defer s.Close()
	var version int
	if err := s.DB().QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 3 {
		t.Fatalf("打开以后表结构应当是第 3 版：%v，%d", err, version)
	}
	var name, push string
	var sizes sql.NullString
	if err := s.DB().QueryRow(`SELECT p.name, v.push_at, v.sizes_push_at FROM registry_versions v
	    JOIN registry_packages p ON p.id = v.package_id`).Scan(&name, &push, &sizes); err != nil {
		t.Fatalf("读原来的行：%v", err)
	}
	if name != "numpy" || push != "2026-11-01T00:00:00Z" || sizes.Valid {
		t.Errorf("原来的行应当在、新列是空的：%s %s %v", name, push, sizes)
	}
}

func ParseUTCOrDie(s string) (t time.Time) {
	t, _ = ParseUTC(s)
	return
}
