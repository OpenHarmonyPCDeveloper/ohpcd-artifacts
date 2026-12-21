package cnb

import "testing"

// 拉取次数：版本标签上是 0 时取包的，与旧采集相同；都没有时才是 0，并且不因此丢掉这一行。
func TestPullCountFallsThroughZero(t *testing.T) {
	if got := pullCountOr(0, 8882, 7); got != 8882 {
		t.Fatalf("标签上是 0 时应当取包的：%d", got)
	}
	if got := pullCountOr(nil, "12", 3); got != 12 {
		t.Fatalf("应当按顺序取第一个能读出、不是 0 的：%d", got)
	}
	if got := pullCountOr(0, nil, "x"); got != 0 {
		t.Fatalf("都没有时应当是 0：%d", got)
	}
	rows, unnamed := PyRows(Config{}, "pypi", []Package{{
		Name: "PyNaCl", ListItem: map[string]any{"pull_count": 8882},
		Detail: map[string]any{"pull_count": 8882, "address": "https://pypi.cnb.cool/-/registries/PyNaCl"},
		Tags:   []map[string]any{{"name": "1.3.0", "pull_count": 0}, {"name": "1.5.0", "pull_count": 12}},
	}})
	if unnamed != 0 || len(rows) != 2 || rows[0].PullCount != 8882 || rows[1].PullCount != 12 {
		t.Fatalf("行不对：%+v", rows)
	}
	row, ok := MapToRegRow(Config{}, "conan", map[string]any{"name": "zlib", "version": "1.3"}, map[string]any{"pull_count": 0})
	if !ok || row.PullCount != 0 || row.Name != "zlib" {
		t.Fatalf("拉取次数是 0 的包也要写成一行：%+v %v", row, ok)
	}
}
