package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

func TestStatusFile(t *testing.T) {
	p := Paths{DataDir: t.TempDir(), RunDir: t.TempDir()}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := ReadStatus(p); err == nil {
		t.Fatal("状态文件还不存在时应当报错")
	}

	// 1. 运行中：开始时写一次，结果是 running，没有结束时间。
	var seenInRun StatusDoc
	err := WithRun(context.Background(), p, "registry", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		doc, err := ReadStatus(p)
		if err != nil {
			t.Fatal(err)
		}
		seenInRun = doc
		return Outcome{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := seenInRun.Jobs["registry"]; s.LastResult != ResultRunning || s.LastRunID == "" || s.LastStartedAt == "" || s.LastEndedAt != "" {
		t.Fatalf("运行中的条目不对: %+v", s)
	}
	if seenInRun.SchemaVersion != StatusSchemaVersion {
		t.Fatalf("状态文件的版本不对: %d", seenInRun.SchemaVersion)
	}
	doc, err := ReadStatus(p)
	if err != nil {
		t.Fatal(err)
	}
	s := doc.Jobs["registry"]
	if s.LastResult != ResultOK || s.LastRunID != seenInRun.Jobs["registry"].LastRunID || s.LastEndedAt == "" || s.LastDurationSeconds < 0 {
		t.Fatalf("成功结束的条目不对: %+v", s)
	}
	if _, err := time.Parse("2006-01-02T15:04:05Z", s.LastStartedAt); err != nil {
		t.Fatalf("开始时间不是世界时、精确到秒的写法: %q", s.LastStartedAt)
	}
	if s.LastOutcome != "" {
		t.Fatalf("不是导出的事没有结论: %+v", s)
	}
	raw, _ := os.ReadFile(p.StatusPath())
	if !strings.HasPrefix(string(raw), "{\n  \"schema_version\": 1,\n  \"updated_at\": \"") {
		t.Fatalf("状态文件的顶层键的顺序不对:\n%s", raw)
	}

	// 2. 失败：也写结束时间与用时，错误摘要最多 500 个字符。
	long := strings.Repeat("错", 600)
	err = WithRun(context.Background(), p, "export", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		return Outcome{Verdict: store.OutcomeChanged}, errors.New(long)
	})
	if err == nil {
		t.Fatal("应当返回错误")
	}
	doc, _ = ReadStatus(p)
	s = doc.Jobs["export"]
	// 运行失败时没有结论：fn 交回的结论不记。
	if s.LastResult != ResultFailed || s.LastEndedAt == "" || s.LastDurationSeconds < 0 || s.LastOutcome != "" {
		t.Fatalf("失败结束的条目不对: %+v", s)
	}
	if n := len([]rune(s.LastError)); n != maxStatusError || !strings.HasSuffix(s.LastError, "…") {
		t.Fatalf("错误摘要应当截到 %d 个字符并以省略号结尾，得到 %d 个: …%s", maxStatusError, n, s.LastError[len(s.LastError)-6:])
	}
	if doc.Jobs["registry"].LastResult != ResultOK {
		t.Fatalf("别的事的条目应当保留: %+v", doc.Jobs)
	}

	// 3. 导出成功：有结论。
	err = WithRun(context.Background(), p, "export", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		return Outcome{Verdict: store.OutcomeUnchanged}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, _ = ReadStatus(p)
	if s = doc.Jobs["export"]; s.LastResult != ResultOK || s.LastOutcome != store.OutcomeUnchanged || s.LastError != "" {
		t.Fatalf("导出成功的条目不对: %+v", s)
	}

	// 4. 文件里各件事按固定的顺序排列。
	raw, _ = os.ReadFile(p.StatusPath())
	text := string(raw)
	if strings.Index(text, `"registry": {`) > strings.Index(text, `"export": {`) {
		t.Fatalf("registry 应当排在 export 前面:\n%s", raw)
	}

	// 5. 上一次运行没有写结束时间：下一次运行开始时记成中断。
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := st.StartRun("brew", nil)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	err = WithRun(context.Background(), p, "brew", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		return Outcome{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err = OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec, err := st.GetRun(stale.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != store.StatusInterrupted || rec.EndedAt == "" || rec.Error == "" {
		t.Fatalf("没有结束的运行应当记成中断: %+v", rec)
	}
	// 没有别的事的运行被误记。
	if rec, _ := st.LastRun("registry"); rec.Status != store.StatusOK {
		t.Fatalf("registry 的运行不应当被改成中断: %+v", rec)
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("短", 500); got != "短" {
		t.Fatalf("短的文字不应当变: %q", got)
	}
	got := truncateRunes(strings.Repeat("a", 10), 5)
	if len([]rune(got)) != 5 || !strings.HasSuffix(got, "…") {
		t.Fatalf("截短的结果不对: %q", got)
	}
}
