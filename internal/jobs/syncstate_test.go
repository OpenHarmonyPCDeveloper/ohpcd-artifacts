package jobs

import (
	"regexp"
	"testing"
	"time"
)

// 写进 support_sync_state 的时刻与旧采集的写法相同（Python 的 str(datetime)）：这一列是文字，接口原样带给前端。
func TestSyncStateNowMatchesOldFormat(t *testing.T) {
	s := syncStateNow()
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(\.\d{6})?\+00:00$`).MatchString(s) {
		t.Fatalf("写法不对：%q", s)
	}
	tm, err := time.Parse("2006-01-02 15:04:05.999999-07:00", s)
	if err != nil {
		t.Fatalf("按这种写法读不回来：%q %v", s, err)
	}
	if d := time.Since(tm); d < 0 || d > time.Minute {
		t.Fatalf("不是现在的时刻：%s", s)
	}
}
