package platform

import (
	"strings"
	"testing"
)

// 版本标签的推送时间：只认带时区的 ISO 8601 写法（制品仓接口给的写法），换成世界时；别的写法报错。
func TestParsePushTime(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-17T06:15:17.000+08:00":      "2026-12-16T22:15:17Z",
		"2026-06-01T00:00:00Z":               "2026-06-01T00:00:00Z",
		" 2026-12-22T19:54:07.123456+08:00 ": "2026-12-22T11:54:07Z",
		"2026-12-17T06:15:17-05:00":          "2026-12-17T11:15:17Z",
	} {
		got, err := ParsePushTime(in)
		if err != nil {
			t.Errorf("%q：不应当报错：%v", in, err)
			continue
		}
		if got.UTC().Format("2006-01-02T15:04:05Z") != want {
			t.Errorf("%q：得到 %s，要的是 %s", in, got, want)
		}
	}
	for _, in := range []string{"", "2026-06-02 00:00:00", "2026-06-02T00:00:00", "yesterday", "1784700000"} {
		if _, err := ParsePushTime(in); err == nil {
			t.Errorf("%q：应当报错", in)
		}
	}
	// 一行：没有推送时间时 ok 为假；读不出来时报错并说出文件名。
	tm, ok, err := (WheelRow{Filename: "a.whl"}).UploadedAt()
	if ok || err != nil || !tm.IsZero() {
		t.Errorf("没有推送时间时 ok 应当为假：%v %v %v", tm, ok, err)
	}
	if _, ok, err := (WheelRow{Filename: "a.whl", PushAt: "2026-06-02"}).UploadedAt(); err == nil || !strings.Contains(err.Error(), "a.whl") {
		t.Errorf("读不出来时应当报错并说出文件名：%v", err)
	} else if ok {
		t.Error("读不出来时 ok 不应当为真")
	}
}
